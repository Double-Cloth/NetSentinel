package analysis

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Double-Cloth/NetSentinel/engine/event"
)

// 补录仅在原批次内查找。采集仅跨同源同代次或已登记受控交接链上的代次。
const investigationScope = `WITH anchor AS (
 SELECT d.id,d.source_host,b.source_id,b.generation FROM datasets d
 LEFT JOIN collection_batches b ON b.dataset_id=d.id WHERE d.id=?
), scope AS (
 SELECT id FROM anchor WHERE source_id IS NULL
 UNION ALL
 SELECT b.dataset_id FROM anchor a JOIN collection_batches b ON b.source_id=a.source_id
 JOIN datasets d ON d.id=b.dataset_id AND d.source_host=a.source_host
 WHERE b.generation=a.generation OR (
 EXISTS(SELECT 1 FROM collection_generations g WHERE g.source_id=a.source_id AND g.generation=a.generation)
 AND EXISTS(SELECT 1 FROM collection_generations g WHERE g.source_id=a.source_id AND g.generation=b.generation))
) `

type ContextPage struct {
	Events          []event.Event
	Alerts          []string
	First, Last     int64
	Collected, More bool
}

func (s *Service) InvestigationContext(ctx context.Context, anchor Alert, trigger event.Event, mode string, offset int) (ContextPage, error) {
	var p ContextPage
	if trigger.ID != anchor.Finding.TriggerEventID || trigger.SourceHost != anchor.SourceHost || trigger.TimeUS != anchor.Finding.TriggerTimeUS || offset < 0 || offset > 1000 {
		return p, ErrInput
	}
	const span = 900_000_000
	lo, hi := trigger.TimeUS-span, trigger.TimeUS+span
	switch mode {
	case "related":
	case "before":
		hi = trigger.TimeUS - 1
	case "later_success", "after":
		lo = trigger.TimeUS + 1
	default:
		return p, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, investigationScope+`SELECT min(e.event_time_us),max(e.event_time_us),(SELECT source_id IS NOT NULL FROM anchor)
 FROM scope s JOIN events e ON s.id=e.dataset_id WHERE e.source=?`, trigger.DatasetID, trigger.Source).Scan(&p.First, &p.Last, &p.Collected)
	if err != nil {
		return p, err
	}
	user, _ := trigger.StringField("user.name")
	args := []any{trigger.DatasetID, lo, hi, trigger.Source, trigger.SrcIP, user}
	query := `SELECT e.event_json,e.id,e.dataset_id,e.event_time_us,e.file_id,e.line_no FROM scope s JOIN events e ON e.dataset_id=s.id
 WHERE e.event_time_us BETWEEN ? AND ? AND e.source=? AND e.src_ip=? AND e.username=?`
	if mode == "later_success" {
		query += ` AND json_extract(e.event_json,'$.kind')='ssh.auth_success'`
	}
	query += " ORDER BY e.event_time_us,e.dataset_id,e.event_index"
	if mode == "related" {
		// 同组要求每一条证据都在授权范围且实体相符，避免任一 IP 命中导致扩权。
		query = `SELECT a.id FROM alerts a JOIN scope s ON a.dataset_id=s.id
 WHERE a.trigger_time_us BETWEEN ? AND ?
 AND NOT EXISTS(SELECT 1 FROM alert_evidence x JOIN events e ON e.id=x.event_id
 WHERE x.alert_id=a.id AND (e.source<>? OR e.src_ip<>? OR e.username<>? OR e.dataset_id NOT IN (SELECT id FROM scope)))
 AND a.id<>? AND EXISTS(SELECT 1 FROM alert_evidence x WHERE x.alert_id=a.id)
 ORDER BY a.trigger_time_us,a.id`
		args = append(args, anchor.ID)
	}
	rows, err := tx.QueryContext(ctx, investigationScope+query+" LIMIT 11 OFFSET ?", append(args, offset)...)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(p.Alerts)+len(p.Events) == 10 {
			p.More = true
			break
		}
		var raw string
		if mode == "related" {
			if err = rows.Scan(&raw); err != nil {
				return p, err
			}
			p.Alerts = append(p.Alerts, raw)
			continue
		}
		var id, batch, file string
		var stamp, line int64
		if err = rows.Scan(&raw, &id, &batch, &stamp, &file, &line); err != nil {
			return p, err
		}
		var e event.Event
		if json.Unmarshal([]byte(raw), &e) != nil || e.Validate() != nil || e.SourceHost != trigger.SourceHost || e.SrcIP != trigger.SrcIP || e.Source != trigger.Source || e.TimeUS < lo || e.TimeUS > hi || (e.User != nil && e.User.Name != user) {
			return p, errInconsistent
		}
		if e.ID != id || e.DatasetID != batch || e.TimeUS != stamp || e.RawRef.FileID != file || e.RawRef.LineNo != line || mode == "later_success" && e.Kind != "ssh.auth_success" {
			return p, errInconsistent
		}
		p.Events = append(p.Events, e)
	}
	return p, rows.Err()
}
