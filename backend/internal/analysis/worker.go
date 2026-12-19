package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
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
	rows, err := tx.QueryContext(ctx, `SELECT id,request_id FROM analysis_tasks WHERE status IN ('running','committing')`)
	if err != nil {
		return err
	}
	type interrupted struct{ id, request string }
	var tasks []interrupted
	for rows.Next() {
		var task interrupted
		if err := rows.Scan(&task.id, &task.request); err != nil {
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
		id := task.id
		if err := repository.ExecRows(ctx, tx, 1, `UPDATE analysis_tasks SET status='failed',error_code='PROCESS_INTERRUPTED',finished_at=? WHERE id=?`, time.Now().UnixMicro(), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM task_findings WHERE task_id=?`, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, "", "analysis.failed", "task", id, task.request, map[string]any{"code": "PROCESS_INTERRUPTED"}, "failure"); err != nil {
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

func (s *Service) claimTask(ctx context.Context, task *Task) ([]byte, error) {
	// 批次写入可能长期占用唯一连接。取得连接后再读时钟，避免领取时间早于入队。
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var raw []byte
	err = conn.QueryRowContext(ctx, `UPDATE analysis_tasks SET status='running',phase='reading',started_at=?
		WHERE id=(SELECT id FROM analysis_tasks WHERE status='queued' ORDER BY created_at,id LIMIT 1)
		RETURNING id,dataset_id,total_events,snapshot_json,snapshot_hash`, time.Now().UnixMicro()).
		Scan(&task.ID, &task.DatasetID, &task.TotalEvents, &raw, &task.SnapshotHash)
	return raw, err
}

func (s *Service) processNext(ctx context.Context) (bool, error) {
	// 原子领取后再解码。单个损坏的快照应进入失败终态，不阻塞队首。
	var task Task
	raw, err := s.claimTask(ctx, &task)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	phase, code := "reading", "INPUT_SNAPSHOT_INVALID"
	var stats engine.RunStats
	runErr := task.decodeSnapshot(raw)
	if runErr == nil {
		stats, runErr = s.execute(ctx, task)
	}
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
		actual, err := scanScope(s.db.QueryRowContext(ctx, scopeQuery, task.DatasetID))
		if err != nil {
			return engine.RunStats{}, err
		}
		if actual != *scope || task.Snapshot.OrderingVersion != scope.ordering() {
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
	iterator := &storedIterator{
		service: s, task: task.ID, dataset: task.DatasetID,
		scope: task.Snapshot.SourceScope, maxEvents: task.Snapshot.Options.MaxEvents,
	}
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
	maxEvents     int
	eventIDs      []string
	batch         []event.Event
	position      int
	lastIndex     int64
	processed     int
}

// 来源前缀只排序一次。多取一个 ID，让引擎仍能区分恰好到达配额与输入超限。
func (i *storedIterator) loadSourceEventIDs(ctx context.Context) error {
	where, args := i.scope.bounds()
	rows, err := i.service.db.QueryContext(ctx, `SELECT e.id FROM `+sourceBatches+`
		JOIN events e ON e.dataset_id=b.dataset_id
		JOIN raw_lines l ON l.file_id=e.file_id AND l.line_no=e.line_no
		WHERE `+where+` ORDER BY e.event_time_us,g.ordinal,b.start_offset+l.byte_offset LIMIT ?`,
		append(args, i.maxEvents+1)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		i.eventIDs = append(i.eventIDs, id)
	}
	return rows.Err()
}

// 每页取完即释放 SQLite 单连接，供进度更新和 Finding 暂存写入使用。
func (i *storedIterator) readPage(ctx context.Context) (*sql.Rows, error) {
	const pageSize = 100
	if i.scope == nil {
		return i.service.db.QueryContext(ctx, `SELECT event_json FROM events WHERE dataset_id=? AND event_index>? ORDER BY event_index LIMIT ?`, i.dataset, i.lastIndex, pageSize)
	}
	if i.processed == 0 {
		if err := i.loadSourceEventIDs(ctx); err != nil {
			return nil, err
		}
	}
	if i.processed == len(i.eventIDs) {
		return nil, nil
	}
	end := min(i.processed+pageSize, len(i.eventIDs))
	page, err := json.Marshal(i.eventIDs[i.processed:end])
	if err != nil {
		return nil, err
	}
	// 数组下标固定页内顺序。缺失的事件产生 NULL，扫描时明确失败。
	return i.service.db.QueryContext(ctx, `SELECT e.event_json FROM json_each(?) p
		LEFT JOIN events e ON e.id=p.value ORDER BY p.key`, string(page))
}

func (i *storedIterator) Next(ctx context.Context) (event.Event, bool, error) {
	if i.position == len(i.batch) {
		if i.task != "" {
			if _, err := i.service.db.ExecContext(ctx, `UPDATE analysis_tasks SET phase='detecting',processed_events=? WHERE id=? AND status='running'`, i.processed, i.task); err != nil {
				return event.Event{}, false, err
			}
		}
		rows, err := i.readPage(ctx)
		if err != nil || rows == nil {
			return event.Event{}, false, err
		}
		i.batch = i.batch[:0]
		i.position = 0
		for rows.Next() {
			var raw string
			var e event.Event
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return e, false, err
			}
			if err := json.Unmarshal([]byte(raw), &e); err != nil {
				rows.Close()
				return e, false, err
			}
			if i.scope != nil {
				if e.ID != i.eventIDs[i.processed+len(i.batch)] {
					rows.Close()
					return e, false, ErrInput
				}
				e.DatasetID = i.scope.datasetID()
				e.Index = int64(i.processed + len(i.batch) + 1)
			}
			i.batch = append(i.batch, e)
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
	i.position++
	i.processed++
	i.lastIndex = e.Index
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
	var requestID string
	err = tx.QueryRowContext(ctx, `UPDATE analysis_tasks SET status='failed',phase=?,error_code=?,finished_at=?,processed_events=?,stats_json=?
		WHERE id=? AND status IN ('running','committing') RETURNING request_id`, phase, code, time.Now().UnixMicro(), stats.InputEvents, string(raw), id).Scan(&requestID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := audit(ctx, tx, "", "analysis.failed", "task", id, requestID, map[string]any{"phase": phase, "code": code}, "failure"); err != nil {
		return err
	}
	return tx.Commit()
}
