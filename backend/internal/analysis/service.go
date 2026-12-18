// Package analysis 将固定输入交给独立引擎，以可靠队列和事务发布任务、告警及证据。
package analysis

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"runtime/debug"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

//go:embed r001.json
var builtinSpec []byte

var (
	ErrInput              = errors.New("分析参数无效，请选择就绪数据集及来源匹配的已发布规则版本")
	ErrNoMatchingRules    = errors.New("这台主机没有启用适合该日志的规则。请指定规则版本，或请管理员在规则库中启用规则。")
	ErrEngineVersion      = errors.New("当前引擎不支持快照中的规则语义版本")
	ErrPermission         = errors.New("当前角色无权创建分析任务")
	ErrNotFound           = errors.New("任务、规则或告警不存在")
	ErrConflict           = errors.New("幂等键已用于其他请求，或原任务尚未结束")
	ErrQueueFull          = errors.New("分析队列已满，请稍后重试")
	ErrEventTimeRegressed = errors.New("新批次事件时间早于已发布来源事件")
	keySyntax             = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)
)

type Task struct {
	DisplayName     string          `json:"display_name"`
	RowVersion      int64           `json:"row_version"`
	Deleted         bool            `json:"deleted,omitempty"`
	ID              string          `json:"id"`
	DatasetID       string          `json:"dataset_id"`
	SourceHost      string          `json:"source_host"`
	FirstEventUS    int64           `json:"first_event_us"`
	LastEventUS     int64           `json:"last_event_us"`
	CreatedBy       string          `json:"created_by"`
	Origin          string          `json:"origin"`
	CreatedAt       int64           `json:"created_at_us"`
	Snapshot        Snapshot        `json:"snapshot"`
	SnapshotHash    string          `json:"snapshot_hash"`
	TotalEvents     int             `json:"total_events"`
	ProcessedEvents int             `json:"processed_events"`
	Status          string          `json:"status"`
	Phase           string          `json:"phase"`
	ErrorCode       string          `json:"error_code,omitempty"`
	NewAlerts       int             `json:"new_alerts"`
	ReusedAlerts    int             `json:"reused_alerts"`
	Stats           json.RawMessage `json:"stats"`
	StartedAt       int64           `json:"started_at_us,omitempty"`
	FinishedAt      int64           `json:"finished_at_us,omitempty"`
}

type Service struct {
	db    *sql.DB
	build string
	wake  chan struct{}
}

func hash(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func NewService(ctx context.Context, db *sql.DB) (*Service, error) {
	compiled, err := rule.Compile(rule.Snapshot{Spec: builtinSpec, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		return nil, err
	}
	fixed := rule.Snapshot{Spec: compiled.JSON(), Version: 1, SpecHash: compiled.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion}
	build := "development"
	modified := false
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				build = setting.Value
			}
			if setting.Key == "vcs.modified" && setting.Value == "true" {
				modified = true
			}
		}
	}
	if modified {
		build += "+dirty"
	}
	s := &Service{db: db, build: build, wake: make(chan struct{}, 1)}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	insert, err := tx.ExecContext(ctx, `INSERT INTO rule_versions(rule_id,version,spec_json,spec_hash,engine_semantics_version,created_at)
		VALUES('R-001',1,?,?,?,?) ON CONFLICT(rule_id,version) DO NOTHING`, string(fixed.Spec), fixed.SpecHash, fixed.SemanticsVersion, time.Now().UnixMicro())
	if err != nil {
		return nil, err
	}
	var storedHash, semantics, storedSpec string
	if err := tx.QueryRowContext(ctx, `SELECT spec_hash,engine_semantics_version,spec_json FROM rule_versions WHERE rule_id='R-001' AND version=1`).Scan(&storedHash, &semantics, &storedSpec); err != nil {
		return nil, err
	}
	if storedHash != fixed.SpecHash || semantics != fixed.SemanticsVersion {
		return nil, errors.New("已发布 R-001 v1 与当前构建不一致")
	}
	if _, err := rule.Compile(rule.Snapshot{Spec: json.RawMessage(storedSpec), Version: 1, SpecHash: storedHash, SemanticsVersion: semantics}); err != nil {
		return nil, err
	}
	count, err := insert.RowsAffected()
	if err != nil {
		return nil, err
	}
	if count == 1 {
		if err := audit(ctx, tx, "", "rules.install", "rule", "R-001", rand.Text(), map[string]any{"version": 1, "spec_hash": fixed.SpecHash}, "success"); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s, nil
}

func audit(ctx context.Context, tx *sql.Tx, actor, action, kind, id, requestID string, change any, result string) error {
	raw, err := json.Marshal(change)
	if err != nil {
		return err
	}
	var actorValue any
	if actor != "" {
		actorValue = actor
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs VALUES(?,?,?,?,?,?,?,?,?)`, rand.Text(), actorValue, action, kind, id, requestID, string(raw), result, time.Now().UnixMicro())
	return err
}

// EnqueueReady 由数据集发布事务调用。意图和不可变输入共同提交，重试复用唯一意图。
func (s *Service) EnqueueReady(ctx context.Context, tx *sql.Tx, d dataset.Dataset) error {
	if d.Status != "ready" {
		return nil
	}
	total := d.ValidLines
	var scope *SourceScope
	if d.Batch != nil {
		frozen, err := scanScope(tx.QueryRowContext(ctx, scopeQuery, d.ID))
		if err != nil {
			return err
		}
		prior := frozen
		prior.EndOffset = d.Batch.StartOffset
		where, args := prior.bounds()
		var previous, current sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MAX(e.event_time_us) FROM `+sourceBatches+
			` JOIN events e ON b.dataset_id=e.dataset_id WHERE `+where, args...).Scan(&previous); err != nil {
			return err
		}
		if err := tx.QueryRowContext(ctx, `SELECT MIN(event_time_us) FROM events WHERE dataset_id=?`, d.ID).Scan(&current); err != nil {
			return err
		}
		if previous.Valid && current.Valid && current.Int64 < previous.Int64 {
			return ErrEventTimeRegressed
		}
		scope = &frozen
		total, err = scope.countEvents(ctx, tx)
		if err != nil {
			return err
		}
	}
	selected, err := selectRules(ctx, tx, d.Format, d.SourceHost, nil)
	if err != nil || len(selected) == 0 {
		return err
	}
	snapshot := s.snapshot(d, selected)
	if scope != nil {
		snapshot.SourceScope = scope
		snapshot.OrderingVersion = scope.ordering()
	}
	var identity any = selected
	if len(selected) == 1 {
		identity = selected[0]
	}
	raw, err := json.Marshal(identity)
	if err != nil {
		return err
	}
	var existing string
	ruleSetHash := hash(raw)
	err = tx.QueryRowContext(ctx, `SELECT task_id FROM analysis_intents WHERE dataset_id=? AND rule_set_hash=?`, d.ID, ruleSetHash).Scan(&existing)
	if err == nil {
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	id, err := s.enqueue(ctx, tx, "", "automatic", rand.Text(), snapshot, total)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO analysis_intents VALUES(?,?,?)`, d.ID, ruleSetHash, id)
	if err == nil {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return err
}

func (s *Service) enqueue(ctx context.Context, tx *sql.Tx, actor, origin, requestID string, snapshot Snapshot, total int) (string, error) {
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM analysis_tasks WHERE status IN ('queued','running','committing')`).Scan(&pending); err != nil {
		return "", err
	}
	if pending >= 256 {
		return "", ErrQueueFull
	}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	id := rand.Text()
	var actorValue any
	if actor != "" {
		actorValue = actor
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO analysis_tasks(id,dataset_id,created_by,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events) VALUES(?,?,?,?,?,?,?,?,?)`, id, snapshot.DatasetID, actorValue, origin, time.Now().UnixMicro(), requestID, string(raw), hash(raw), total)
	if err != nil {
		return "", err
	}
	if err := audit(ctx, tx, actor, "analysis.create", "task", id, requestID, map[string]any{"dataset_id": snapshot.DatasetID, "origin": origin, "snapshot_hash": hash(raw)}, "success"); err != nil {
		return "", err
	}
	return id, nil
}

func (s *Service) Create(ctx context.Context, actor, requestID, key, datasetID, original string, refs ...RuleRef) (Task, error) {
	if !keySyntax.MatchString(key) || (datasetID == "") == (original == "") || (original != "" && refs != nil) {
		return Task{}, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Task{}, err
	}
	defer tx.Rollback()
	var role string
	if err := tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id=? AND enabled=1`, actor).Scan(&role); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrPermission
		}
		return Task{}, err
	}
	if role != "admin" && role != "analyst" {
		return Task{}, ErrPermission
	}
	operation, requestHash := "analysis.rerun", hash([]byte(original))
	if original == "" {
		operation = "analysis.create"
		requestHash, err = manualRequestHash(datasetID, refs)
		if err != nil {
			return Task{}, err
		}
	}
	var previousHash, id string
	err = tx.QueryRowContext(ctx, `SELECT request_hash,resource_id FROM idempotency_records WHERE actor_id=? AND operation=? AND key=?`, actor, operation, key).Scan(&previousHash, &id)
	if err == nil {
		if requestHash != previousHash {
			// v0.1 显式指定 R-001 v1 与省略规则共用仅含数据集的请求摘要。
			legacyRules := refs == nil || (len(refs) == 1 && refs[0] == (RuleRef{"R-001", 1}))
			if original != "" || previousHash != hash([]byte(datasetID)) || !legacyRules {
				return Task{}, ErrConflict
			}
		}
		return scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE id=?`, id))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Task{}, err
	}
	var snapshot Snapshot
	var total int
	origin := "manual"
	if original != "" {
		previous, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE id=?`, original))
		if err != nil {
			return Task{}, err
		}
		if previous.Status != "succeeded" && previous.Status != "failed" {
			return Task{}, ErrConflict
		}
		snapshot, total, origin = previous.Snapshot, previous.TotalEvents, "rerun"
		for _, entry := range snapshot.selectedRules() {
			if entry.SemanticsVersion != rule.SemanticsVersion {
				return Task{}, ErrEngineVersion
			}
		}
	} else {
		var d dataset.Dataset
		err := tx.QueryRowContext(ctx, `SELECT id,digest,parser_version,format,source_host,status,valid_lines FROM active_datasets WHERE id=?`, datasetID).Scan(&d.ID, &d.Digest, &d.ParserVersion, &d.Format, &d.SourceHost, &d.Status, &d.ValidLines)
		if errors.Is(err, sql.ErrNoRows) {
			return Task{}, ErrNotFound
		}
		if err != nil {
			return Task{}, err
		}
		if d.Status != "ready" {
			return Task{}, ErrInput
		}
		scope, scopeErr := scanScope(tx.QueryRowContext(ctx, scopeQuery, d.ID))
		if scopeErr != nil && !errors.Is(scopeErr, sql.ErrNoRows) {
			return Task{}, scopeErr
		}
		selected, err := selectRules(ctx, tx, d.Format, d.SourceHost, refs)
		if err != nil {
			return Task{}, err
		}
		if len(selected) == 0 {
			return Task{}, ErrNoMatchingRules
		}
		snapshot, total = s.snapshot(d, selected), d.ValidLines
		if scopeErr == nil {
			snapshot.SourceScope = &scope
			snapshot.OrderingVersion = scope.ordering()
			total, err = scope.countEvents(ctx, tx)
			if err != nil {
				return Task{}, err
			}
		}
	}
	id, err = s.enqueue(ctx, tx, actor, origin, requestID, snapshot, total)
	if err != nil {
		return Task{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO idempotency_records VALUES(?,?,?,?,?)`, actor, operation, key, requestHash, id); err != nil {
		return Task{}, err
	}
	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE id=?`, id))
	if err != nil {
		return Task{}, err
	}
	if err := tx.Commit(); err != nil {
		return Task{}, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return task, nil
}

const taskColumns = taskRunColumns + `,display_name,row_version,deleted`
const taskRunColumns = `id,dataset_id,COALESCE(created_by,''),origin,created_at,snapshot_json,snapshot_hash,total_events,processed_events,status,phase,error_code,new_alerts,reused_alerts,stats_json,started_at,finished_at,
 (SELECT source_host FROM datasets WHERE id=analysis_tasks.dataset_id),
 (SELECT event_time_us FROM events WHERE dataset_id=analysis_tasks.dataset_id ORDER BY event_time_us LIMIT 1),
 (SELECT event_time_us FROM events WHERE dataset_id=analysis_tasks.dataset_id ORDER BY event_time_us DESC LIMIT 1)`

type scanner interface{ Scan(...any) error }

func scanTask(row scanner) (Task, error) {
	return scanTaskFields(row, true)
}

func scanTaskFields(row scanner, metadata bool) (Task, error) {
	var task Task
	var snapshot, stats string
	fields := []any{&task.ID, &task.DatasetID, &task.CreatedBy, &task.Origin, &task.CreatedAt, &snapshot, &task.SnapshotHash, &task.TotalEvents, &task.ProcessedEvents, &task.Status, &task.Phase, &task.ErrorCode, &task.NewAlerts, &task.ReusedAlerts, &stats, &task.StartedAt, &task.FinishedAt, &task.SourceHost, &task.FirstEventUS, &task.LastEventUS}
	if metadata {
		fields = append(fields, &task.DisplayName, &task.RowVersion, &task.Deleted)
	}
	err := row.Scan(fields...)
	if errors.Is(err, sql.ErrNoRows) {
		return task, ErrNotFound
	}
	if err != nil {
		return task, err
	}
	if err := json.Unmarshal([]byte(snapshot), &task.Snapshot); err != nil {
		return task, err
	}
	task.Stats = json.RawMessage(stats)
	return task, nil
}

var ErrTaskVersion = errors.New("任务版本已变化、已删除或尚未结束，请刷新后核对")

// ManageTask 仅修改列表信息。已移出的任务仍可按 ID 查阅和回放。
func (s *Service) ManageTask(ctx context.Context, id string, version int64, name string, remove bool, actor, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = requireAdmin(ctx, tx, actor); err != nil {
		return err
	}
	var current int64
	var deleted bool
	var status string
	err = tx.QueryRowContext(ctx, "SELECT row_version,deleted,status FROM analysis_tasks WHERE id=?", id).Scan(&current, &deleted, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if deleted || current != version || remove && (status != "succeeded" && status != "failed") {
		return ErrTaskVersion
	}
	action := "task.rename"
	if remove {
		action = "task.delete"
		_, err = tx.ExecContext(ctx, "UPDATE analysis_tasks SET deleted=1,row_version=row_version+1 WHERE id=?", id)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE analysis_tasks SET display_name=?,row_version=row_version+1 WHERE id=?", name, id)
	}
	if err != nil {
		return err
	}
	if err = audit(ctx, tx, actor, action, "task", id, requestID, map[string]any{"row_version": version + 1}, "success"); err != nil {
		return err
	}
	return tx.Commit()
}
