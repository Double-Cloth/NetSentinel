package dataset

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

var (
	ErrPurgeBusy    = errors.New("补录、采集、分析、调查、试跑或告警发送尚未结束，请稍后刷新清除范围")
	ErrPurgeChanged = errors.New("清除范围已变化，请刷新并重新确认")
)

type PurgeScope struct {
	Datasets       int64  `json:"datasets"`
	Lines          int64  `json:"lines"`
	Attempts       int64  `json:"attempts"`
	Tasks          int64  `json:"tasks"`
	Sandboxes      int64  `json:"sandboxes"`
	Alerts         int64  `json:"alerts"`
	Actions        int64  `json:"actions"`
	Deliveries     int64  `json:"deliveries"`
	Investigations int64  `json:"investigations"`
	Conversations  int64  `json:"conversations"`
	Revision       string `json:"revision"`
}

type PurgeResult struct {
	PurgeScope
	CleanupPending bool `json:"cleanup_pending"`
}

func (s *Service) PreviewPurge(ctx context.Context, actorID string) (PurgeScope, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PurgeScope{}, err
	}
	defer tx.Rollback()
	return purgeScope(ctx, tx, actorID)
}

func purgeScope(ctx context.Context, tx *sql.Tx, actorID string) (PurgeScope, error) {
	var scope PurgeScope
	if err := requireAdmin(ctx, tx, actorID); err != nil {
		return scope, err
	}
	var busy bool
	err := tx.QueryRowContext(ctx, `SELECT
 EXISTS(SELECT 1 FROM collection_attempts WHERE status IN ('queued','running')) OR
 EXISTS(SELECT 1 FROM analysis_tasks WHERE status IN ('queued','running','committing')) OR
 EXISTS(SELECT 1 FROM sandbox_tasks WHERE status IN ('queued','running')) OR
 EXISTS(SELECT 1 FROM investigations WHERE status IN ('queued','running')) OR
 EXISTS(SELECT 1 FROM notification_deliveries WHERE alert_id IS NOT NULL AND status='sending')`).Scan(&busy)
	if err != nil {
		return scope, err
	}
	if busy {
		return scope, ErrPurgeBusy
	}

	// 包含单项逻辑删除的数据集。用新记录的随机标识区分两次清除前后数量相等的数据。
	var lastDataset, lastAttempt, lastTask, lastSandbox, lastInvestigation string
	err = tx.QueryRowContext(ctx, `SELECT count(*),COALESCE(sum(total_lines),0),
 (SELECT count(*) FROM collection_attempts),(SELECT count(*) FROM analysis_tasks),
 (SELECT count(*) FROM sandbox_tasks),(SELECT count(*) FROM alerts),
 (SELECT count(*) FROM alert_actions),(SELECT count(*) FROM notification_deliveries WHERE alert_id IS NOT NULL),
 (SELECT count(*) FROM investigations),COALESCE((SELECT id FROM investigations ORDER BY rowid DESC LIMIT 1),''),
 COALESCE((SELECT id FROM datasets ORDER BY rowid DESC LIMIT 1),''),
 COALESCE((SELECT id FROM collection_attempts ORDER BY rowid DESC LIMIT 1),''),
 COALESCE((SELECT id FROM analysis_tasks ORDER BY rowid DESC LIMIT 1),''),
 COALESCE((SELECT id FROM sandbox_tasks ORDER BY rowid DESC LIMIT 1),'')
 FROM datasets`).Scan(&scope.Datasets, &scope.Lines, &scope.Attempts, &scope.Tasks, &scope.Sandboxes, &scope.Alerts, &scope.Actions, &scope.Deliveries, &scope.Investigations, &lastInvestigation, &lastDataset, &lastAttempt, &lastTask, &lastSandbox)
	if err != nil {
		return scope, err
	}
	var lastConversation string
	var turns int64
	if err := tx.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(row_version),0),
 COALESCE((SELECT id FROM agent_conversations ORDER BY updated_at DESC,id LIMIT 1),'') FROM agent_conversations`).
		Scan(&scope.Conversations, &turns, &lastConversation); err != nil {
		return scope, err
	}
	raw, err := json.Marshal([]any{actorID, scope, lastDataset, lastAttempt, lastTask, lastSandbox, lastInvestigation, lastConversation, turns})
	if err != nil {
		return scope, err
	}
	scope.Revision = hash(raw)
	return scope, nil
}

// Purge 只移除确认范围内的本地原文。事务失败时仍保留所有文件，提交后中断由 RecoverRaw 补偿。
func (s *Service) Purge(ctx context.Context, revision, actorID, requestID string) (PurgeResult, error) {
	var result PurgeResult
	if !s.publishing.TryLock() {
		return result, ErrPurgeBusy
	}
	defer s.publishing.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	scope, err := purgeScope(ctx, tx, actorID)
	if err != nil {
		return result, err
	}
	if scope.Revision != revision || scope == (PurgeScope{Revision: revision}) {
		return result, ErrPurgeChanged
	}
	names, err := purgeFiles(ctx, tx)
	if err != nil {
		return result, err
	}
	change, err := json.Marshal(scope)
	if err != nil {
		return result, err
	}
	auditID := rand.Text()
	if err = repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
 VALUES (?,?,'dataset.purge','dataset','all',?,?,'success',?)`, auditID, actorID, requestID, string(change), time.Now().UTC().UnixMicro()); err != nil {
		return result, err
	}
	if err = repository.ExecRows(ctx, tx, 1, `INSERT INTO log_purge_commands(audit_id) VALUES (?)`, auditID); err != nil {
		return result, err
	}
	// 迁移损坏或清除触发器未完整执行时，绝不移除仍有引用的原文。
	var remaining bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM log_purge_commands)
		OR EXISTS(SELECT 1 FROM agent_conversations)
		OR EXISTS(SELECT 1 FROM investigations) OR EXISTS(SELECT 1 FROM investigation_cancellations)
		OR EXISTS(SELECT 1 FROM datasets) OR EXISTS(SELECT 1 FROM source_files)
		OR EXISTS(SELECT 1 FROM events) OR EXISTS(SELECT 1 FROM raw_lines)
		OR EXISTS(SELECT 1 FROM dataset_labels) OR EXISTS(SELECT 1 FROM dataset_deletions)
		OR EXISTS(SELECT 1 FROM analysis_tasks) OR EXISTS(SELECT 1 FROM analysis_intents)
		OR EXISTS(SELECT 1 FROM task_findings) OR EXISTS(SELECT 1 FROM task_alerts)
		OR EXISTS(SELECT 1 FROM idempotency_records) OR EXISTS(SELECT 1 FROM sandbox_tasks)
		OR EXISTS(SELECT 1 FROM alerts) OR EXISTS(SELECT 1 FROM alert_actions) OR EXISTS(SELECT 1 FROM alert_evidence)
		OR EXISTS(SELECT 1 FROM notification_deliveries WHERE alert_id IS NOT NULL)
		OR EXISTS(SELECT 1 FROM collection_batches) OR EXISTS(SELECT 1 FROM collection_attempts)
		OR EXISTS(SELECT 1 FROM collection_requests WHERE operation LIKE 'retry/%' OR operation LIKE 'test/%')`).Scan(&remaining); err != nil {
		return result, err
	}
	if remaining {
		return result, errors.New("日志清除未完成，事务已回滚")
	}
	if err = tx.Commit(); err != nil {
		return result, err
	}
	result.PurgeScope = scope
	for _, name := range names {
		path := filepath.Join(s.directory, name)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || os.Remove(path) != nil {
			result.CleanupPending = true
		}
	}
	if len(names) > 0 && syncDirectory(s.directory) != nil {
		result.CleanupPending = true
	}
	return result, nil
}

func purgeFiles(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT storage_name FROM source_files`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if !rawObjectName.MatchString(name) {
			return nil, ErrIntegrity
		}
		names = append(names, name)
	}
	return names, rows.Err()
}
