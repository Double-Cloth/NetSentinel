package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
)

type Filter struct {
	Limit, Offset                                               int
	SourceHost, Origin, Search                                  string
	Status, DatasetID, Severity, RuleID, IP, TaskID, AssigneeID string
	FromUS, ToUS                                                *int64
}

func (f Filter) valid() bool {
	return len(f.SourceHost) <= 8192 && utf8.ValidString(f.SourceHost) && !strings.ContainsAny(f.SourceHost, "\x00\r\n") &&
		pagination.Valid(f.Limit, f.Offset) && len(f.AssigneeID) <= 128 && len(f.DatasetID) <= 128 && len(f.TaskID) <= 128 && len(f.RuleID) <= 128 && len(f.Status) <= 32 && len(f.Severity) <= 32 && len(f.IP) <= 64 && (f.FromUS == nil || f.ToUS == nil || *f.FromUS <= *f.ToUS)
}

func (s *Service) Task(ctx context.Context, id string) (Task, error) {
	return scanTask(s.db.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE id=?`, id))
}

func (s *Service) Tasks(ctx context.Context, f Filter) (pagination.Page[Task], error) {
	page := pagination.New[Task](f.Limit, f.Offset)
	if !f.valid() {
		return page, ErrInput
	}
	where, args := []string{"deleted=0"}, []any{}
	if f.Origin != "" {
		where = append(where, "origin=?")
		args = append(args, f.Origin)
	}
	if f.Search != "" {
		where = append(where, "(id=? OR instr(lower(display_name),lower(?))>0)")
		args = append(args, f.Search, f.Search)
	}
	if f.FromUS != nil {
		where = append(where, "created_at>=?")
		args = append(args, *f.FromUS)
	}
	if f.ToUS != nil {
		where = append(where, "created_at<=?")
		args = append(args, *f.ToUS)
	}
	if f.Status != "" {
		where = append(where, "status=?")
		args = append(args, f.Status)
	}
	if f.DatasetID != "" {
		where = append(where, "dataset_id=?")
		args = append(args, f.DatasetID)
	}
	if host := strings.TrimSpace(f.SourceHost); host != "" {
		where = append(where, "dataset_id IN (SELECT id FROM datasets WHERE instr(lower(source_host), lower(?)) > 0)")
		args = append(args, host)
	}
	args = append(args, f.Limit+1, f.Offset)
	rows, err := s.db.QueryContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE `+strings.Join(where, " AND ")+` ORDER BY created_at DESC,id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		task, err := scanTask(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, task)
	}
	return page, rows.Err()
}

type Alert = AlertRecord[finding.Finding]

type AlertRecord[T any] struct {
	RuleName         string `json:"rule_name"`
	ID               string `json:"id"`
	SourceHost       string `json:"source_host"`
	Finding          T      `json:"finding"`
	Status           string `json:"status"`
	AssigneeID       string `json:"assignee_id"`
	AssigneeUsername string `json:"assignee_username"`
	RowVersion       int64  `json:"row_version"`
	CreatedAt        int64  `json:"created_at_us"`
}

// 列表只取界面实际展示的字段，完整证据仍由详情和证据分页读取。
type FindingSummary struct {
	RuleID        string `json:"rule_id"`
	RuleVersion   int    `json:"rule_version"`
	Severity      string `json:"severity"`
	TriggerTimeUS int64  `json:"trigger_time_us"`
	GroupValues   []any  `json:"group_values"`
}

const summaryPayload = `json_object('rule_id',a.rule_id,'rule_version',a.rule_version,
    'severity',a.severity,'trigger_time_us',a.trigger_time_us,'group_values',a.payload_json->'$.group_values')`

const alertColumns = `a.id,a.payload_json,` + alertMetadata
const alertMetadata = `a.status,COALESCE(a.assignee_id,''),COALESCE((SELECT username FROM users WHERE id=a.assignee_id),''),a.row_version,a.created_at,(SELECT source_host FROM datasets WHERE id=a.dataset_id),
 COALESCE((SELECT json_extract(v.spec_json,'$.name') FROM rule_versions v WHERE v.rule_id=a.rule_id AND v.version=a.rule_version),'')`

// 引擎字段可含完整 int64，接口重新编码时须保留原始数字。
func decodeStoredJSON(raw string, dest any) error {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(dest)
}

func scanAlert(row scanner) (Alert, error) {
	return scanAlertRecord[finding.Finding](row)
}

func scanAlertRecord[T any](row scanner) (AlertRecord[T], error) {
	var alert AlertRecord[T]
	var raw string
	if err := row.Scan(&alert.ID, &raw, &alert.Status, &alert.AssigneeID, &alert.AssigneeUsername, &alert.RowVersion, &alert.CreatedAt, &alert.SourceHost, &alert.RuleName); err != nil {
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

type AlertPage = AlertList[finding.Finding]

type AlertList[T any] struct {
	pagination.Page[AlertRecord[T]]
	Total int `json:"total"`
}

func (s *Service) Alerts(ctx context.Context, f Filter) (AlertPage, error) {
	return listAlerts[finding.Finding](ctx, s.db, f, alertColumns)
}

func (s *Service) AlertSummaries(ctx context.Context, f Filter) (AlertList[FindingSummary], error) {
	return listAlerts[FindingSummary](ctx, s.db, f, "a.id,"+summaryPayload+","+alertMetadata)
}

// AlertSummariesByID 在同一快照按输入顺序读取处置所需字段，避免逐条加载证据。
// 缺失的编号不返回，调用方按编号核对，不能按位置替换目标。
func (s *Service) AlertSummariesByID(ctx context.Context, ids []string) ([]AlertRecord[FindingSummary], error) {
	if !pagination.Valid(len(ids), 0) {
		return nil, ErrInput
	}
	for _, id := range ids {
		if id == "" || len(id) > 128 {
			return nil, ErrInput
		}
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT a.id,`+summaryPayload+","+alertMetadata+
		` FROM json_each(?) i JOIN alerts a ON a.id=i.value ORDER BY i.key`, string(raw))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var alerts []AlertRecord[FindingSummary]
	for rows.Next() {
		alert, err := scanAlertRecord[FindingSummary](rows)
		if err != nil {
			return nil, err
		}
		alerts = append(alerts, alert)
	}
	return alerts, rows.Err()
}

func listAlerts[T any](ctx context.Context, db *sql.DB, f Filter, columns string) (AlertList[T], error) {
	page := AlertList[T]{Page: pagination.New[AlertRecord[T]](f.Limit, f.Offset)}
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
	if host := strings.TrimSpace(f.SourceHost); host != "" {
		where = append(where, "a.dataset_id IN (SELECT id FROM datasets WHERE instr(lower(source_host), lower(?)) > 0)")
		args = append(args, host)
	}
	if f.IP != "" {
		where = append(where, `EXISTS(SELECT 1 FROM alert_evidence ae JOIN events e ON e.id=ae.event_id WHERE ae.alert_id=a.id AND e.src_ip=?)`)
		args = append(args, f.IP)
	}
	from := " FROM alerts a"
	if f.TaskID != "" {
		// (task_id,alert_id) 唯一。由任务找到关联项，避免逐条探测全部历史告警。
		from += " JOIN task_alerts ta ON ta.alert_id=a.id"
		where = append(where, "ta.task_id=?")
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
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	filter := from + " WHERE " + strings.Join(where, " AND ")
	if err := tx.QueryRowContext(ctx, `SELECT count(*)`+filter, args...).Scan(&page.Total); err != nil {
		return page, err
	}
	if f.Offset >= page.Total {
		return page, nil
	}
	page.HasMore = f.Offset+f.Limit < page.Total
	args = append(args, f.Limit, f.Offset)
	const order = " ORDER BY a.trigger_time_us DESC,a.id"
	pageSQL := filter + order + " LIMIT ? OFFSET ?"
	if f.TaskID != "" {
		// 关联项需要重新排序。只对当前页取证据载荷、主机和规则名称。
		pageSQL = " FROM (SELECT a.id" + pageSQL + ") p JOIN alerts a ON a.id=p.id" + order
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+columns+pageSQL, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		alert, err := scanAlertRecord[T](rows)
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

func (s *Service) Evidence(ctx context.Context, id string, f Filter) (pagination.Page[Evidence], error) {
	page := pagination.New[Evidence](f.Limit, f.Offset)
	if !f.valid() {
		return page, ErrInput
	}
	// 同一快照读取发布时的引用和事件，防止清除日志时把缺失的证据当成空页。
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var payload []byte
	err = tx.QueryRowContext(ctx, "SELECT payload_json FROM alerts WHERE id=?", id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return page, ErrNotFound
	}
	if err != nil {
		return page, err
	}
	var snapshot struct {
		Evidence []finding.Evidence `json:"evidence"`
	}
	if err := json.Unmarshal(payload, &snapshot); err != nil {
		return page, err
	}
	refs := snapshot.Evidence
	if len(refs) == 0 {
		return page, errInconsistent
	}
	rows, err := tx.QueryContext(ctx, `SELECT ordinal,stage_id,event_json FROM alert_evidence ae JOIN events e ON e.id=ae.event_id WHERE ae.alert_id=? AND ordinal>? ORDER BY ordinal LIMIT ?`, id, f.Offset, f.Limit+1)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		var evidence Evidence
		var raw string
		if err := rows.Scan(&evidence.Ordinal, &evidence.StageID, &raw); err != nil {
			return page, err
		}
		if err := json.Unmarshal([]byte(raw), &evidence.Event); err != nil {
			return page, err
		}
		if evidence.Ordinal != f.Offset+len(page.Items)+1 || evidence.Ordinal > len(refs) {
			return page, errInconsistent
		}
		ref := refs[evidence.Ordinal-1]
		if ref.EventID != evidence.Event.ID || ref.TimeUS != evidence.Event.TimeUS || ref.StageID != evidence.StageID || ref.RawRef != evidence.Event.RawRef {
			return page, errInconsistent
		}
		// 告警使用运行快照中的事件编号，原文仍通过事件所属批次定位。
		evidence.Event.Index = ref.EventIndex
		page.Items = append(page.Items, evidence)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	remaining := max(0, len(refs)-f.Offset)
	if len(page.Items) != min(remaining, f.Limit) || page.HasMore != (remaining > f.Limit) {
		return page, errInconsistent
	}
	return page, nil
}
