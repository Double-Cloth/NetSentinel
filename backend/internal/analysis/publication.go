package analysis

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/notify"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

var errInconsistent = errors.New("检测结果身份、摘要或证据不一致")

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
	newCount, reusedCount, err := publishFindings(ctx, tx, task, stats.Findings)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(struct {
		engine.RunStats
		EngineBuild string `json:"engine_build"`
	}{stats, s.build})
	if err != nil {
		return err
	}
	if err := repository.ExecRows(ctx, tx, 1, `UPDATE analysis_tasks SET status='succeeded',phase='completed',processed_events=total_events,new_alerts=?,reused_alerts=?,stats_json=?,finished_at=? WHERE id=? AND status='committing'`, newCount, reusedCount, string(raw), time.Now().UnixMicro(), task.ID); err != nil {
		return err
	}
	if err := audit(ctx, tx, "", "analysis.succeeded", "task", task.ID, requestID, map[string]any{"new_alerts": newCount, "reused_alerts": reusedCount}, "success"); err != nil {
		return err
	}
	if err := repository.ExecRows(ctx, tx, stats.Findings, `DELETE FROM task_findings WHERE task_id=?`, task.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// 每次只读取一个暂存结果。遍历期间只写正式表，游标关闭后再清理暂存表。
func publishFindings(ctx context.Context, tx *sql.Tx, task Task, expected int) (int, int, error) {
	rows, err := tx.QueryContext(ctx, `SELECT fingerprint,result_digest,payload_json FROM task_findings WHERE task_id=? ORDER BY fingerprint`, task.ID)
	if err != nil {
		return 0, 0, err
	}
	defer rows.Close()
	var total, created, reused int
	for rows.Next() {
		var fingerprint, digest, raw string
		if err := rows.Scan(&fingerprint, &digest, &raw); err != nil {
			return 0, 0, err
		}
		var f finding.Finding
		if err := decodeStoredJSON(raw, &f); err != nil {
			return 0, 0, err
		}
		if f.Fingerprint != fingerprint || f.ResultDigest != digest {
			return 0, 0, errInconsistent
		}
		// 本次运行的暂存载荷由 json.Marshal 生成。拒绝重复键和大小写别名，
		// 避免 Go 复核摘要与 SQLite 提取证据时采用不同的字段值。
		encoded, err := json.Marshal(f)
		if err != nil || string(encoded) != raw {
			return 0, 0, errInconsistent
		}
		// 同时复核载荷本身，防止两个摘要字段一致但证据或解释已被改写。
		if err := f.Seal(); err != nil {
			return 0, 0, err
		}
		if f.Fingerprint != fingerprint || f.ResultDigest != digest {
			return 0, 0, errInconsistent
		}
		total++
		if scope := task.Snapshot.SourceScope; scope != nil {
			if f.DatasetID != scope.datasetID() {
				return 0, 0, errInconsistent
			}
			var owner string
			if err := tx.QueryRowContext(ctx, `SELECT dataset_id FROM events WHERE id=?`, f.TriggerEventID).Scan(&owner); err != nil {
				return 0, 0, err
			}
			// 历史触发只用于重建状态，由拥有触发事件的批次发布。
			if owner != task.DatasetID {
				continue
			}
		} else if f.DatasetID != task.DatasetID {
			return 0, 0, errInconsistent
		}
		isNew, err := publishAlert(ctx, tx, task, f, raw)
		if err != nil {
			return 0, 0, err
		}
		if isNew {
			created++
		} else {
			reused++
		}
	}
	if err := rows.Err(); err != nil {
		return 0, 0, err
	}
	if total != expected {
		return 0, 0, errInconsistent
	}
	return created, reused, nil
}

func publishAlert(ctx context.Context, tx *sql.Tx, task Task, f finding.Finding, raw string) (bool, error) {
	var id, digest string
	err := tx.QueryRowContext(ctx, `SELECT id,result_digest FROM alerts WHERE fingerprint=?`, f.Fingerprint).Scan(&id, &digest)
	isNew := errors.Is(err, sql.ErrNoRows)
	switch {
	case isNew:
		id = rand.Text()
		if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO alerts(id,fingerprint,result_digest,dataset_id,rule_id,rule_version,severity,trigger_time_us,payload_json,created_at)
			VALUES(?,?,?,?,?,?,?,?,?,?)`, id, f.Fingerprint, f.ResultDigest, task.DatasetID, f.RuleID, f.RuleVersion, f.Severity, f.TriggerTimeUS, raw, time.Now().UnixMicro()); err != nil {
			return false, err
		}
		if err := insertEvidence(ctx, tx, task, id, raw, len(f.Evidence)); err != nil {
			return false, err
		}
		if err := notify.EnqueueAlert(ctx, tx, id, task.DatasetID, f); err != nil {
			return false, err
		}
	case err != nil:
		return false, err
	case digest != f.ResultDigest:
		return false, errInconsistent
	}
	err = repository.ExecRows(ctx, tx, 1, `INSERT INTO task_alerts VALUES(?,?,?)`, task.ID, id, isNew)
	return isNew, err
}

func insertEvidence(ctx context.Context, tx *sql.Tx, task Task, alertID, raw string, expected int) error {
	// 数组下标固定证据顺序，联接限制证据所属输入。缺失或越界的引用令整个事务回滚。
	query := `INSERT INTO alert_evidence(alert_id,ordinal,event_id,stage_id)
		SELECT ?,ref.key+1,e.id,COALESCE(ref.value->>'stage_id','')
		FROM json_each(?, '$.evidence') ref CROSS JOIN events e ON e.id=(ref.value->>'event_id')`
	args := []any{alertID, raw}
	if scope := task.Snapshot.SourceScope; scope != nil {
		where, bounds := scope.bounds()
		query += ` CROSS JOIN collection_batches b ON b.dataset_id=e.dataset_id` + generationJoin + ` WHERE ` + where
		args = append(args, bounds...)
	} else {
		query += ` WHERE e.dataset_id=?`
		args = append(args, task.DatasetID)
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(expected) {
		return errInconsistent
	}
	return nil
}
