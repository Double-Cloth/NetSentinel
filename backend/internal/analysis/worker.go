package analysis

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

// Recover 仅由单实例服务在启动 Worker 前执行，queued 保留，中断执行明确失败。
func (s *Service) Recover(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM analysis_tasks WHERE status IN ('running','committing')`)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `UPDATE analysis_tasks SET status='failed',error_code='PROCESS_INTERRUPTED',finished_at=? WHERE id=?`, time.Now().UnixMicro(), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM task_findings WHERE task_id=?`, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, "", "analysis.failed", "task", id, rand.Text(), map[string]any{"code": "PROCESS_INTERRUPTED"}, "failure"); err != nil {
			return err
		}
	}
	if err := s.recoverSandbox(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		worked, err := s.processNext(ctx)
		if err != nil {
			logger.Error("后台分析失败", "error", err)
		}
		sandboxWorked, sandboxErr := s.processSandbox(ctx)
		if sandboxErr != nil {
			logger.Error("沙箱执行失败", "error", sandboxErr)
		}
		if (worked || sandboxWorked) && err == nil && sandboxErr == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-ticker.C:
		}
	}
}

func (s *Service) processNext(ctx context.Context) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	task, err := scanTask(tx.QueryRowContext(ctx, `SELECT `+taskColumns+` FROM analysis_tasks WHERE status='queued' ORDER BY created_at,id LIMIT 1`))
	if errors.Is(err, ErrNotFound) {
		tx.Rollback()
		return false, nil
	}
	if err != nil {
		tx.Rollback()
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE analysis_tasks SET status='running',phase='reading',started_at=? WHERE id=? AND status='queued'`, time.Now().UnixMicro(), task.ID)
	if err != nil {
		tx.Rollback()
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	phase, code := "reading", "INPUT_SNAPSHOT_INVALID"
	stats, runErr := s.execute(ctx, task)
	if runErr == nil {
		phase, code = "committing", "RESULT_COMMIT_FAILED"
		_, runErr = s.db.ExecContext(ctx, `UPDATE analysis_tasks SET status='committing',phase='committing' WHERE id=? AND status='running'`, task.ID)
		if runErr == nil {
			runErr = s.publish(ctx, task, stats)
		}
	} else {
		var engineErr *engine.Error
		if errors.As(runErr, &engineErr) {
			phase, code = engineErr.Phase, engineErr.Code
		}
	}
	if runErr == nil {
		return true, nil
	}
	if errors.Is(runErr, errInconsistent) {
		code = "RESULT_INCONSISTENT"
	}
	failureCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.fail(failureCtx, task.ID, phase, code, stats); err != nil {
		return true, fmt.Errorf("记录任务失败: %w（执行错误: %v）", err, runErr)
	}
	return true, runErr
}

func (s *Service) execute(ctx context.Context, task Task) (engine.RunStats, error) {
	var digest, parser, status string
	if err := s.db.QueryRowContext(ctx, `SELECT digest,parser_version,status FROM datasets WHERE id=?`, task.DatasetID).Scan(&digest, &parser, &status); err != nil {
		return engine.RunStats{}, err
	}
	if digest != task.Snapshot.DatasetDigest || parser != task.Snapshot.ParserVersion || status != "ready" || task.DatasetID != task.Snapshot.DatasetID {
		return engine.RunStats{}, ErrInput
	}
	if scope := task.Snapshot.SourceScope; scope != nil {
		var source, generation string
		var end int64
		if err := s.db.QueryRowContext(ctx, `SELECT source_id,generation,end_offset FROM collection_batches WHERE dataset_id=?`, task.DatasetID).Scan(&source, &generation, &end); err != nil {
			return engine.RunStats{}, err
		}
		if source != scope.SourceID || generation != scope.Generation || end != scope.EndOffset || task.Snapshot.OrderingVersion != "event-time-source-offset-v2" {
			return engine.RunStats{}, ErrInput
		}
	}
	selected := task.Snapshot.selectedRules()
	compiled := make([]rule.CompiledRule, 0, len(selected))
	for _, entry := range selected {
		c, err := rule.Compile(entry)
		if err != nil {
			return engine.RunStats{}, err
		}
		compiled = append(compiled, c)
	}
	iterator := &storedIterator{service: s, task: task.ID, dataset: task.DatasetID, scope: task.Snapshot.SourceScope}
	stats, err := engine.Run(ctx, iterator, compiled, task.Snapshot.Options, &stagingSink{service: s, task: task.ID})
	if err != nil {
		return stats, err
	}
	if stats.InputEvents != task.TotalEvents {
		return stats, errors.New("固定输入条数不一致")
	}
	_, err = s.db.ExecContext(ctx, `UPDATE analysis_tasks SET processed_events=? WHERE id=? AND status='running'`, stats.InputEvents, task.ID)
	return stats, err
}

type storedIterator struct {
	service       *Service
	task, dataset string
	scope         *SourceScope
	batch         []event.Event
	batchOffsets  []int64
	position      int
	lastIndex     int64
	lastTime      int64
	lastOffset    int64
	processed     int
}

func (i *storedIterator) Next(ctx context.Context) (event.Event, bool, error) {
	if i.position == len(i.batch) {
		if i.task != "" {
			if _, err := i.service.db.ExecContext(ctx, `UPDATE analysis_tasks SET phase='detecting',processed_events=? WHERE id=? AND status='running'`, i.processed, i.task); err != nil {
				return event.Event{}, false, err
			}
		}
		var rows *sql.Rows
		var err error
		if i.scope == nil {
			rows, err = i.service.db.QueryContext(ctx, `SELECT event_json FROM events WHERE dataset_id=? AND event_index>? ORDER BY event_index LIMIT 100`, i.dataset, i.lastIndex)
		} else {
			rows, err = i.service.db.QueryContext(ctx, `SELECT e.event_json,b.start_offset+l.byte_offset FROM events e
				JOIN collection_batches b ON b.dataset_id=e.dataset_id
				JOIN raw_lines l ON l.file_id=e.file_id AND l.line_no=e.line_no
				WHERE b.source_id=? AND b.generation=? AND b.end_offset<=?
				AND (?=0 OR (e.event_time_us,b.start_offset+l.byte_offset)>(?,?))
				ORDER BY e.event_time_us,b.start_offset+l.byte_offset LIMIT 100`,
				i.scope.SourceID, i.scope.Generation, i.scope.EndOffset, i.processed, i.lastTime, i.lastOffset)
		}
		if err != nil {
			return event.Event{}, false, err
		}
		i.batch = nil
		i.batchOffsets = nil
		i.position = 0
		for rows.Next() {
			var raw string
			var e event.Event
			var offset int64
			if i.scope == nil {
				err = rows.Scan(&raw)
			} else {
				err = rows.Scan(&raw, &offset)
			}
			if err != nil {
				rows.Close()
				return e, false, err
			}
			if err := json.Unmarshal([]byte(raw), &e); err != nil {
				rows.Close()
				return e, false, err
			}
			if i.scope != nil {
				e.DatasetID = i.scope.datasetID()
				e.Index = int64(i.processed + len(i.batch) + 1)
			}
			i.batch = append(i.batch, e)
			i.batchOffsets = append(i.batchOffsets, offset)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return event.Event{}, false, err
		}
		if len(i.batch) == 0 {
			return event.Event{}, false, nil
		}
	}
	e := i.batch[i.position]
	offset := i.batchOffsets[i.position]
	i.position++
	i.processed++
	i.lastIndex = e.Index
	i.lastTime = e.TimeUS
	i.lastOffset = offset
	return e, true, nil
}

type stagingSink struct {
	service *Service
	task    string
}

func (s *stagingSink) Write(ctx context.Context, f finding.Finding) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	_, err = s.service.db.ExecContext(ctx, `INSERT INTO task_findings VALUES(?,?,?,?)`, s.task, f.Fingerprint, f.ResultDigest, string(raw))
	return err
}

var errInconsistent = errors.New("相同指纹的结果摘要不一致")

func (s *Service) publish(ctx context.Context, task Task, stats engine.RunStats) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current, requestID string
	if err := tx.QueryRowContext(ctx, `SELECT status,request_id FROM analysis_tasks WHERE id=?`, task.ID).Scan(&current, &requestID); err != nil {
		return err
	}
	if current != "committing" {
		return ErrConflict
	}
	rows, err := tx.QueryContext(ctx, `SELECT payload_json FROM task_findings WHERE task_id=? ORDER BY fingerprint`, task.ID)
	if err != nil {
		return err
	}
	var findings []finding.Finding
	for rows.Next() {
		var raw string
		var f finding.Finding
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return err
		}
		if err := json.Unmarshal([]byte(raw), &f); err != nil {
			rows.Close()
			return err
		}
		findings = append(findings, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(findings) != stats.Findings {
		return errInconsistent
	}
	newCount, reusedCount := 0, 0
	for _, f := range findings {
		if scope := task.Snapshot.SourceScope; scope != nil {
			if f.DatasetID != scope.datasetID() {
				return errInconsistent
			}
			var triggerDataset string
			if err := tx.QueryRowContext(ctx, `SELECT dataset_id FROM events WHERE id=?`, f.TriggerEventID).Scan(&triggerDataset); err != nil {
				return err
			}
			// 历史触发只用于重建检测状态，由拥有触发事件的批次发布告警。
			if triggerDataset != task.DatasetID {
				continue
			}
		}
		var id, digest string
		err := tx.QueryRowContext(ctx, `SELECT id,result_digest FROM alerts WHERE fingerprint=?`, f.Fingerprint).Scan(&id, &digest)
		isNew := errors.Is(err, sql.ErrNoRows)
		if err != nil && !isNew {
			return err
		}
		if !isNew && digest != f.ResultDigest {
			return errInconsistent
		}
		if isNew {
			id = rand.Text()
			raw, err := json.Marshal(f)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO alerts(id,fingerprint,result_digest,dataset_id,rule_id,rule_version,severity,trigger_time_us,payload_json,created_at) VALUES(?,?,?,?,?,?,?,?,?,?)`, id, f.Fingerprint, f.ResultDigest, task.DatasetID, f.RuleID, f.RuleVersion, f.Severity, f.TriggerTimeUS, string(raw), time.Now().UnixMicro()); err != nil {
				return err
			}
			for ordinal, e := range f.Evidence {
				if scope := task.Snapshot.SourceScope; scope != nil {
					var count int
					if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM events e JOIN collection_batches b ON b.dataset_id=e.dataset_id
						WHERE e.id=? AND b.source_id=? AND b.generation=? AND b.end_offset<=?`, e.EventID, scope.SourceID, scope.Generation, scope.EndOffset).Scan(&count); err != nil {
						return err
					}
					if count != 1 {
						return errInconsistent
					}
				} else {
					var datasetID string
					if err := tx.QueryRowContext(ctx, `SELECT dataset_id FROM events WHERE id=?`, e.EventID).Scan(&datasetID); err != nil {
						return err
					}
					if datasetID != task.DatasetID {
						return errInconsistent
					}
				}
				if _, err := tx.ExecContext(ctx, `INSERT INTO alert_evidence VALUES(?,?,?,?)`, id, ordinal+1, e.EventID, e.StageID); err != nil {
					return err
				}
			}
			newCount++
		} else {
			reusedCount++
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO task_alerts VALUES(?,?,?)`, task.ID, id, isNew); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(struct {
		engine.RunStats
		EngineBuild string `json:"engine_build"`
	}{stats, s.build})
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE analysis_tasks SET status='succeeded',phase='completed',processed_events=total_events,new_alerts=?,reused_alerts=?,stats_json=?,finished_at=? WHERE id=? AND status='committing'`, newCount, reusedCount, string(raw), time.Now().UnixMicro(), task.ID); err != nil {
		return err
	}
	if err := audit(ctx, tx, "", "analysis.succeeded", "task", task.ID, requestID, map[string]any{"new_alerts": newCount, "reused_alerts": reusedCount}, "success"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM task_findings WHERE task_id=?`, task.ID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) fail(ctx context.Context, id, phase, code string, stats engine.RunStats) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	raw, err := json.Marshal(struct {
		engine.RunStats
		EngineBuild string `json:"engine_build"`
	}{stats, s.build})
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE analysis_tasks SET status='failed',phase=?,error_code=?,finished_at=?,processed_events=?,stats_json=? WHERE id=? AND status IN ('running','committing')`, phase, code, time.Now().UnixMicro(), stats.InputEvents, string(raw), id)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	if err := audit(ctx, tx, "", "analysis.failed", "task", id, rand.Text(), map[string]any{"phase": phase, "code": code}, "failure"); err != nil {
		return err
	}
	return tx.Commit()
}
