package analysis

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

// SandboxTask 与正式任务、告警和通知完全分开，只保存有界的临时结果。
type SandboxTask struct {
	ID        string            `json:"id"`
	DatasetID string            `json:"dataset_id"`
	Status    string            `json:"status"`
	ErrorCode string            `json:"error_code,omitempty"`
	Snapshot  Snapshot          `json:"snapshot,omitzero"`
	Findings  []finding.Finding `json:"findings"`
	Stats     engine.RunStats   `json:"stats"`
	CreatedAt int64             `json:"created_at_us"`
	ExpiresAt int64             `json:"expires_at_us"`
}

func sandboxActor(ctx context.Context, db ruleReader, actor string) (string, error) {
	var role string
	err := db.QueryRowContext(ctx, `SELECT role FROM users WHERE id=? AND enabled=1`, actor).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && role != "admin" && role != "analyst") {
		return "", ErrPermission
	}
	return role, err
}

const sandboxColumns = `id,dataset_id,status,error_code,snapshot_json,result_json,stats_json,created_at,expires_at`

func scanSandbox(row scanner) (SandboxTask, error) {
	var task SandboxTask
	var snapshot, result, stats string
	err := row.Scan(&task.ID, &task.DatasetID, &task.Status, &task.ErrorCode, &snapshot, &result, &stats, &task.CreatedAt, &task.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return task, ErrNotFound
	}
	if err != nil {
		return task, err
	}
	if err := decodeStoredJSON(snapshot, &task.Snapshot); err != nil || task.Snapshot.DatasetID != task.DatasetID {
		task.Snapshot = Snapshot{}
		task.ErrorCode = "INPUT_SNAPSHOT_INVALID"
	}
	if err := decodeStoredJSON(result, &task.Findings); err != nil {
		return task, err
	}
	err = decodeStoredJSON(stats, &task.Stats)
	return task, err
}

func (s *Service) Sandbox(ctx context.Context, actor, id string) (SandboxTask, error) {
	role, err := sandboxActor(ctx, s.db, actor)
	if err != nil {
		return SandboxTask{}, err
	}
	return scanSandbox(s.db.QueryRowContext(ctx, `SELECT `+sandboxColumns+` FROM sandbox_tasks WHERE id=? AND expires_at>? AND (actor_id=? OR ?='admin')`, id, time.Now().UnixMicro(), actor, role))
}

func (s *Service) CreateSandbox(ctx context.Context, actor, requestID, key, datasetID string, spec json.RawMessage) (SandboxTask, error) {
	if !keySyntax.MatchString(key) || datasetID == "" {
		return SandboxTask{}, ErrInput
	}
	draft, err := compileDraft(spec)
	if err != nil {
		return SandboxTask{}, err
	}
	requestHash := hash([]byte(datasetID + ":" + draft.Hash))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return SandboxTask{}, err
	}
	defer tx.Rollback()
	if _, err := sandboxActor(ctx, tx, actor); err != nil {
		return SandboxTask{}, err
	}
	// 已过期的运行中任务仍持有唯一键，等它完成后才能复用。
	now := time.Now()
	if _, err := tx.ExecContext(ctx, `DELETE FROM sandbox_tasks WHERE expires_at<=? AND status!='running'`, now.UnixMicro()); err != nil {
		return SandboxTask{}, err
	}
	var existing, previous string
	var expires int64
	err = tx.QueryRowContext(ctx, `SELECT id,request_hash,expires_at FROM sandbox_tasks WHERE actor_id=? AND idempotency_key=?`, actor, key).Scan(&existing, &previous, &expires)
	if err == nil {
		if expires <= now.UnixMicro() || previous != requestHash {
			return SandboxTask{}, ErrConflict
		}
		return scanSandbox(tx.QueryRowContext(ctx, `SELECT `+sandboxColumns+` FROM sandbox_tasks WHERE id=?`, existing))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return SandboxTask{}, err
	}
	var d dataset.Dataset
	if err := tx.QueryRowContext(ctx, `SELECT id,digest,parser_version,format,status,valid_lines FROM active_datasets WHERE id=?`, datasetID).Scan(&d.ID, &d.Digest, &d.ParserVersion, &d.Format, &d.Status, &d.ValidLines); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			err = ErrNotFound
		}
		return SandboxTask{}, err
	}
	source, _, _ := strings.Cut(d.Format, "_")
	var config struct {
		Source string `json:"source"`
	}
	if err := json.Unmarshal(draft.Spec, &config); err != nil {
		return SandboxTask{}, err
	}
	if d.Status != "ready" || d.ValidLines < 1 || d.ValidLines > 10000 || source != config.Source {
		return SandboxTask{}, ErrInput
	}
	var pending, own int
	if err := tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(sum(actor_id=?),0) FROM sandbox_tasks WHERE status IN ('queued','running')`, actor).Scan(&pending, &own); err != nil {
		return SandboxTask{}, err
	}
	if pending >= 32 || own >= 4 {
		return SandboxTask{}, ErrQueueFull
	}
	snapshot := s.snapshot(d, []rule.Snapshot{{Spec: draft.Spec, SpecHash: draft.Hash, SemanticsVersion: rule.SemanticsVersion}})
	snapshot.Options = engine.RunOptions{MaxEvents: 10000, MaxGroups: 2000, MaxBufferedRefs: 10000, MaxStateBytes: 8 * 1024 * 1024, MaxFindings: 200, MaxEvidenceRefs: 2000}
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return SandboxTask{}, err
	}
	id := rand.Text()
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO sandbox_tasks(id,actor_id,dataset_id,idempotency_key,request_hash,request_id,snapshot_json,created_at,expires_at) VALUES(?,?,?,?,?,?,?,?,?)`, id, actor, d.ID, key, requestHash, requestID, string(raw), now.UnixMicro(), now.Add(24*time.Hour).UnixMicro()); err != nil {
		return SandboxTask{}, err
	}
	if err := audit(ctx, tx, actor, "sandbox.create", "sandbox", id, requestID, map[string]any{"dataset_id": d.ID, "spec_hash": draft.Hash}, "success"); err != nil {
		return SandboxTask{}, err
	}
	task, err := scanSandbox(tx.QueryRowContext(ctx, `SELECT `+sandboxColumns+` FROM sandbox_tasks WHERE id=?`, id))
	if err != nil {
		return task, err
	}
	if err := tx.Commit(); err != nil {
		return SandboxTask{}, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return task, nil
}

type sandboxSink struct{ findings []finding.Finding }

func (s *Service) recoverSandbox(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id,actor_id,request_id FROM sandbox_tasks WHERE status='running'`)
	if err != nil {
		return err
	}
	type interrupted struct{ id, actor, request string }
	var tasks []interrupted
	for rows.Next() {
		var task interrupted
		if err := rows.Scan(&task.id, &task.actor, &task.request); err != nil {
			rows.Close()
			return err
		}
		tasks = append(tasks, task)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, task := range tasks {
		if err := repository.ExecRows(ctx, tx, 1, `UPDATE sandbox_tasks SET status='failed',error_code='PROCESS_INTERRUPTED',result_json='[]' WHERE id=?`, task.id); err != nil {
			return err
		}
		if err := audit(ctx, tx, task.actor, "sandbox.failed", "sandbox", task.id, task.request, map[string]any{"error_code": "PROCESS_INTERRUPTED"}, "failure"); err != nil {
			return err
		}
	}
	return nil
}

func (s *sandboxSink) Write(_ context.Context, f finding.Finding) error {
	s.findings = append(s.findings, f)
	return nil
}

func (s *Service) claimSandbox(ctx context.Context, task *SandboxTask) ([]byte, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `DELETE FROM sandbox_tasks WHERE expires_at<=? AND status!='running'`, time.Now().UnixMicro()); err != nil {
		return nil, err
	}
	// 由同一条语句选择和领取，未取得执行权时不会读到任务。
	var raw []byte
	err = conn.QueryRowContext(ctx, `UPDATE sandbox_tasks SET status='running'
		WHERE id=(SELECT id FROM sandbox_tasks WHERE status='queued' AND expires_at>? ORDER BY created_at,id LIMIT 1)
		RETURNING id,dataset_id,snapshot_json`, time.Now().UnixMicro()).Scan(&task.ID, &task.DatasetID, &raw)
	return raw, err
}

func (s *Service) processSandbox(ctx context.Context) (bool, error) {
	var task SandboxTask
	raw, err := s.claimSandbox(ctx, &task)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if json.Unmarshal(raw, &task.Snapshot) != nil || task.Snapshot.DatasetID != task.DatasetID {
		return true, s.completeSandbox(ctx, task.ID, "failed", "INPUT_SNAPSHOT_INVALID", []finding.Finding{}, engine.RunStats{})
	}
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var digest, parser, status string
	var total int
	inputErr := s.db.QueryRowContext(runCtx, `SELECT digest,parser_version,status,valid_lines FROM datasets WHERE id=?`, task.DatasetID).Scan(&digest, &parser, &status, &total)
	compiled, runErr := rule.Compile(task.Snapshot.Rule)
	if inputErr != nil {
		runErr = inputErr
	} else if digest != task.Snapshot.DatasetDigest || parser != task.Snapshot.ParserVersion || status != "ready" {
		runErr = ErrInput
	}
	sink := &sandboxSink{findings: []finding.Finding{}}
	var stats engine.RunStats
	if runErr == nil {
		stats, runErr = engine.Run(runCtx, &storedIterator{service: s, dataset: task.DatasetID}, []rule.CompiledRule{compiled}, task.Snapshot.Options, sink)
	}
	if runErr == nil && stats.InputEvents != total {
		runErr = ErrInput
	}
	state, code := "succeeded", ""
	if runErr != nil {
		state, code = "failed", "SANDBOX_FAILED"
		var engineErr *engine.Error
		if errors.As(runErr, &engineErr) {
			code = engineErr.Code
		}
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			code = "SANDBOX_TIMEOUT"
		}
		sink.findings = []finding.Finding{}
	}
	return true, s.completeSandbox(ctx, task.ID, state, code, sink.findings, stats)
}

func (s *Service) completeSandbox(ctx context.Context, id, state, code string, findings []finding.Finding, stats engine.RunStats) error {
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer finishCancel()
	err := s.finishSandbox(finishCtx, id, state, code, findings, stats)
	if err == nil {
		return nil
	}
	// 未更新行也可能是写入被跳过。兜底仍限定 running，不能覆盖已提交的终态。
	fallbackCtx, fallbackCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer fallbackCancel()
	fallback := s.finishSandbox(fallbackCtx, id, "failed", "SANDBOX_COMMIT_FAILED", []finding.Finding{}, stats)
	return errors.Join(err, fallback)
}

func (s *Service) finishSandbox(ctx context.Context, id, state, code string, findings []finding.Finding, stats engine.RunStats) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	findingsJSON, err := json.Marshal(findings)
	if err != nil {
		return err
	}
	statsJSON, err := json.Marshal(stats)
	if err != nil {
		return err
	}
	var actor, requestID string
	err = tx.QueryRowContext(ctx, `UPDATE sandbox_tasks SET status=?,error_code=?,result_json=?,stats_json=?
		WHERE id=? AND status='running' RETURNING actor_id,request_id`, state, code, string(findingsJSON), string(statsJSON), id).Scan(&actor, &requestID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	result := "success"
	if state == "failed" {
		result = "failure"
	}
	if err := audit(ctx, tx, actor, "sandbox."+state, "sandbox", id, requestID, map[string]any{"error_code": code, "findings": len(findings)}, result); err != nil {
		return err
	}
	return tx.Commit()
}
