package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
)

type Filter struct {
	Limit, Offset                                               int
	Status, DatasetID, Severity, RuleID, IP, TaskID, AssigneeID string
	FromUS, ToUS                                                *int64
}

func (f Filter) valid() bool {
	return f.Limit > 0 && f.Limit <= 100 && f.Offset >= 0 && f.Offset <= 1000000 && len(f.AssigneeID) <= 128 && len(f.DatasetID) <= 128 && len(f.TaskID) <= 128 && len(f.RuleID) <= 128 && len(f.Status) <= 32 && len(f.Severity) <= 32 && len(f.IP) <= 64 && (f.FromUS == nil || f.ToUS == nil || *f.FromUS <= *f.ToUS)
}

func (s *Service) Task(ctx context.Context, id string) (Task, error) {
	return scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE id=?`, id))
}

func (s *Service) Tasks(ctx context.Context, f Filter) (auth.Page[Task], error) {
	page := auth.Page[Task]{Items: []Task{}, Limit: f.Limit, Offset: f.Offset}
	if !f.valid() {
		return page, ErrInput
	}
	where, args := []string{"1=1"}, []any{}
	if f.Status != "" {
		where = append(where, "status=?")
		args = append(args, f.Status)
	}
	if f.DatasetID != "" {
		where = append(where, "dataset_id=?")
		args = append(args, f.DatasetID)
	}
	args = append(args, f.Limit+1, f.Offset)
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE `+strings.Join(where, " AND ")+` ORDER BY created_at DESC,id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, task)
	}
	return page, rows.Err()
}

type Alert struct {
	ID               string          `json:"id"`
	Finding          finding.Finding `json:"finding"`
	Status           string          `json:"status"`
	AssigneeID       string          `json:"assignee_id"`
	AssigneeUsername string          `json:"assignee_username"`
	RowVersion       int64           `json:"row_version"`
	CreatedAt        int64           `json:"created_at_us"`
}

const alertColumns = `a.id,a.payload_json,a.status,COALESCE(a.assignee_id,''),COALESCE((SELECT username FROM users WHERE id=a.assignee_id),''),a.row_version,a.created_at`

// 引擎字段可含完整 int64，接口重新编码时须保留原始数字。
func decodeStoredJSON(raw string, dest any) error {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(dest)
}

func scanAlert(row scanner) (Alert, error) {
	var alert Alert
	var raw string
	if err := row.Scan(&alert.ID, &raw, &alert.Status, &alert.AssigneeID, &alert.AssigneeUsername, &alert.RowVersion, &alert.CreatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return alert, ErrNotFound
		}
		return alert, err
	}
	err := decodeStoredJSON(raw, &alert.Finding)
	return alert, err
}

func (s *Service) Alert(ctx context.Context, id string) (Alert, error) {
	return scanAlert(s.db.QueryRowContext(ctx, `SELECT `+alertColumns+` FROM alerts a WHERE a.id=?`, id))
}

type AlertPage struct {
	auth.Page[Alert]
	Total int `json:"total"`
}

func (s *Service) Alerts(ctx context.Context, f Filter) (AlertPage, error) {
	page := AlertPage{Page: auth.Page[Alert]{Items: []Alert{}, Limit: f.Limit, Offset: f.Offset}}
	if !f.valid() {
		return page, ErrInput
	}
	where, args := []string{"1=1"}, []any{}
	status := f.Status
	if status == "active" {
		where = append(where, "a.status IN ('open','acknowledged')")
		status = ""
	}
	for _, item := range []struct{ column, value string }{{"a.dataset_id", f.DatasetID}, {"a.rule_id", f.RuleID}, {"a.status", status}, {"a.severity", f.Severity}, {"a.assignee_id", f.AssigneeID}} {
		if item.value != "" {
			where = append(where, item.column+"=?")
			args = append(args, item.value)
		}
	}
	if f.IP != "" {
		where = append(where, `EXISTS(SELECT 1 FROM alert_evidence ae JOIN events e ON e.id=ae.event_id WHERE ae.alert_id=a.id AND e.src_ip=?)`)
		args = append(args, f.IP)
	}
	if f.TaskID != "" {
		where = append(where, `EXISTS(SELECT 1 FROM task_alerts ta WHERE ta.alert_id=a.id AND ta.task_id=?)`)
		args = append(args, f.TaskID)
	}
	if f.FromUS != nil {
		where = append(where, "a.trigger_time_us>=?")
		args = append(args, *f.FromUS)
	}
	if f.ToUS != nil {
		where = append(where, "a.trigger_time_us<=?")
		args = append(args, *f.ToUS)
	}
	// 计数与分页使用同一快照，避免查询之间的处置或新告警改变筛选结果。
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	filter := ` FROM alerts a WHERE ` + strings.Join(where, " AND ")
	if err := tx.QueryRowContext(ctx, `SELECT count(*)`+filter, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	if f.Offset >= page.Total {
		return page, nil
	}
	page.HasMore = f.Offset+f.Limit < page.Total
	args = append(args, f.Limit, f.Offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+alertColumns+filter+` ORDER BY a.trigger_time_us DESC,a.id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		alert, err := scanAlert(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, alert)
	}
	return page, rows.Err()
}

type Evidence struct {
	Ordinal int         `json:"ordinal"`
	StageID string      `json:"stage_id"`
	Event   event.Event `json:"event"`
}

func (s *Service) Evidence(ctx context.Context, id string, f Filter) (auth.Page[Evidence], error) {
	page := auth.Page[Evidence]{Items: []Evidence{}, Limit: f.Limit, Offset: f.Offset}
	if !f.valid() {
		return page, ErrInput
	}
	alert, err := s.Alert(ctx, id)
	if err != nil {
		return page, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT ordinal,stage_id,event_json FROM alert_evidence ae JOIN events e ON e.id=ae.event_id WHERE ae.alert_id=? ORDER BY ordinal LIMIT ? OFFSET ?`, id, f.Limit+1, f.Offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var evidence Evidence
		var raw string
		if err := rows.Scan(&evidence.Ordinal, &evidence.StageID, &raw); err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.HasMore = true
			break
		}
		if err := json.Unmarshal([]byte(raw), &evidence.Event); err != nil {
			return page, err
		}
		if evidence.Ordinal < 1 || evidence.Ordinal > len(alert.Finding.Evidence) {
			return page, errInconsistent
		}
		ref := alert.Finding.Evidence[evidence.Ordinal-1]
		if ref.EventID != evidence.Event.ID {
			return page, errInconsistent
		}
		// 告警使用运行快照中的事件编号，原文仍通过事件所属批次定位。
		evidence.Event.Index = ref.EventIndex
		page.Items = append(page.Items, evidence)
	}
	return page, rows.Err()
}
