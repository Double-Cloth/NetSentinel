package agent

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

type Service struct {
	db            *sql.DB
	analysis      *analysis.Service
	model         model
	unavailable   string
	wake          chan struct{}
	conversations chan struct{}
	mu            sync.Mutex
	current       string
	cancel        context.CancelFunc
}

type Run struct {
	ID       string `json:"id"`
	AlertID  string `json:"alert_id"`
	ActorID  string `json:"actor_id"`
	Goal     string `json:"goal"`
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Created  int64  `json:"created_at_us"`
	Finished int64  `json:"finished_at_us,omitempty"`
	*Record
	deadline time.Time
}
type History struct {
	pagination.Page[Run]
	Unavailable string `json:"unavailable"`
}

var (
	ErrInput    = errors.New("调查目标、分页或幂等键无效")
	ErrConflict = errors.New("调查已结束或幂等键已用于其他请求")
	ErrBusy     = errors.New("已有进行中的调查或队列已满，请稍后重试")
	ErrDenied   = errors.New("当前账号无权执行此操作")
	ErrDisabled = errors.New("调查未启用或模型配置不完整")
	keyPattern  = regexp.MustCompile("^[A-Za-z0-9_-]{8,128}$")
)

func New(db *sql.DB, a *analysis.Service, cfg Config) *Service {
	m, reason := adapter(cfg)
	return &Service{db: db, analysis: a, model: m, unavailable: reason, wake: make(chan struct{}, 1), conversations: make(chan struct{}, 4)}
}

const columns = `id,alert_id,actor_id,goal,status,reason,created_at,coalesce(finished_at,0)`

func scan(row interface{ Scan(...any) error }, detail bool) (Run, error) {
	var r Run
	var data string
	args := []any{&r.ID, &r.AlertID, &r.ActorID, &r.Goal, &r.Status, &r.Reason, &r.Created, &r.Finished}
	if detail {
		args = append(args, &data)
	}
	if err := row.Scan(args...); err != nil {
		return Run{}, err
	}
	if detail {
		if err := json.Unmarshal([]byte(data), &r.Record); err != nil {
			return Run{}, err
		}
	}
	return r, nil
}

func (s *Service) Detail(ctx context.Context, id string) (Run, error) {
	return scan(s.db.QueryRowContext(ctx, "SELECT "+columns+",record_json FROM investigations WHERE id=?", id), true)
}

func (s *Service) History(ctx context.Context, id string, limit, offset int) (History, error) {
	h := History{pagination.New[Run](limit, offset), s.unavailable}
	if !pagination.Valid(limit, offset) {
		return h, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return h, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, "SELECT id FROM alerts WHERE id=?", id).Scan(&id); err != nil {
		return h, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT "+columns+" FROM investigations WHERE alert_id=? ORDER BY created_at DESC,id LIMIT ? OFFSET ?", id, limit+1, offset)
	if err != nil {
		return h, err
	}
	defer rows.Close()
	for h.Next(rows) {
		r, err := scan(rows, false)
		if err != nil {
			return h, err
		}
		h.Items = append(h.Items, r)
	}
	return h, rows.Err()
}

func actorRole(ctx context.Context, tx *sql.Tx, actor string) (string, error) {
	var role string
	err := tx.QueryRowContext(ctx, "SELECT role FROM users WHERE id=? AND enabled=1", actor).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) || err == nil && role != "admin" && role != "analyst" {
		return "", ErrDenied
	}
	return role, err
}

func audit(ctx context.Context, tx *sql.Tx, actor, request, id, action string) error {
	return repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
 VALUES(?,?,?,'investigation',?,?,'{}','success',?)`, rand.Text(), actor, "investigation."+action, id, request, time.Now().UnixMicro())
}

func (s *Service) Start(ctx context.Context, actor, request, key, alert, goal string) (Run, error) {
	var r Run
	if !keyPattern.MatchString(key) || (goal != "explain" && goal != "related") {
		return r, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if _, err := actorRole(ctx, tx, actor); err != nil {
		return r, err
	}
	r, err = scan(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM investigations WHERE actor_id=? AND request_key=?", actor, key), false)
	if err == nil {
		if r.Goal != goal || r.AlertID != alert {
			return Run{}, ErrConflict
		}
		return r, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	if s.model == nil {
		return r, ErrDisabled
	}
	if err := tx.QueryRowContext(ctx, "SELECT id FROM alerts WHERE id=?", alert).Scan(&alert); err != nil {
		return r, err
	}
	var busy bool
	if err := tx.QueryRowContext(ctx, `SELECT count(*)>=8 OR coalesce(max(actor_id=?),0) FROM investigations WHERE status IN ('queued','running')`, actor).Scan(&busy); err != nil {
		return r, err
	}
	if busy {
		return r, ErrBusy
	}
	r = Run{ID: rand.Text(), ActorID: actor, Goal: goal, AlertID: alert, Status: "queued", Created: time.Now().UnixMicro()}
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO investigations(id,alert_id,actor_id,goal,request_key,status,created_at) VALUES(?,?,?,?,?,'queued',?)`, r.ID, alert, actor, goal, key, r.Created); err != nil {
		return r, err
	}
	if err := audit(ctx, tx, actor, request, r.ID, "start"); err != nil {
		return r, err
	}
	if err := tx.Commit(); err != nil {
		return r, err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return r, nil
}

func (s *Service) Cancel(ctx context.Context, actor, request, key, id string) (Run, error) {
	var r Run
	if !keyPattern.MatchString(key) {
		return r, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	role, err := actorRole(ctx, tx, actor)
	if err != nil {
		return r, err
	}
	r, err = scan(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM investigations WHERE id=?", id), false)
	if err != nil {
		return r, err
	}
	if role != "admin" && actor != r.ActorID {
		return r, ErrDenied
	}
	var previous string
	err = tx.QueryRowContext(ctx, "SELECT run_id FROM investigation_cancellations WHERE actor_id=? AND request_key=?", actor, key).Scan(&previous)
	if err == nil && previous == id {
		return r, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	if err == nil || r.Status != "queued" && r.Status != "running" {
		return r, ErrConflict
	}
	r.Status, r.Reason, r.Finished = "cancelled", "已手动取消", time.Now().UnixMicro()
	if err := repository.ExecRows(ctx, tx, 1, `UPDATE investigations SET status=?,reason=?,finished_at=? WHERE id=? AND status IN ('queued','running')`, r.Status, r.Reason, r.Finished, id); err != nil {
		return r, err
	}
	if err := repository.ExecRows(ctx, tx, 1, "INSERT INTO investigation_cancellations VALUES(?,?,?)", actor, key, id); err != nil {
		return r, err
	}
	if err := audit(ctx, tx, actor, request, id, "cancel"); err != nil {
		return r, err
	}
	if err := tx.Commit(); err != nil {
		return r, err
	}
	s.mu.Lock()
	if s.current == id && s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	return r, nil
}

func (s *Service) Recover(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `UPDATE investigations SET status='failed',reason='服务重启中断，请手动重试',finished_at=? WHERE status IN ('running','queued')`, time.Now().UnixMicro())
	return err
}

func (s *Service) authorized(ctx context.Context, r Run) bool {
	var ok bool
	return s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM investigations i JOIN users u ON i.actor_id=u.id
 WHERE i.id=? AND i.status='running' AND u.enabled=1 AND u.role IN ('admin','analyst'))`, r.ID).Scan(&ok) == nil && ok
}

func (s *Service) progress(ctx context.Context, id string, out *Record) error {
	var updated string
	return s.db.QueryRowContext(ctx, "UPDATE investigations SET record_json=? WHERE id=? AND status='running' RETURNING id", encoded(out), id).Scan(&updated)
}

// 仅一个独立 worker 领取任务。领取语句结束后才等待模型，取消与发布由终态条件互斥。
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		r, err := scan(s.db.QueryRowContext(ctx, `UPDATE investigations SET status='running' WHERE id=(
 SELECT id FROM investigations WHERE status='queued' ORDER BY created_at,id LIMIT 1) RETURNING `+columns), false)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			case <-s.wake:
			}
			continue
		}
		s.execute(ctx, r)
	}
}

func (s *Service) execute(parent context.Context, r Run) {
	r.deadline = time.Now().Add(90 * time.Second)
	ctx, cancel := context.WithDeadline(parent, r.deadline)
	s.mu.Lock()
	s.current, s.cancel = r.ID, cancel
	s.mu.Unlock()
	defer func() { cancel(); s.mu.Lock(); s.current, s.cancel = "", nil; s.mu.Unlock() }()
	// 模型长时间未回复时也检查撤权，避免等到下一轮才中止。
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if !s.authorized(ctx, r) {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-done }()
	out := &Record{}
	status, reason := "failed", "调查运行异常"
	defer func() {
		if recover() != nil {
			status, reason = "failed", "调查运行异常"
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status, reason = "failed", "调查超时"
		} else if ctx.Err() != nil {
			status, reason = "failed", "服务中断"
		}
		if status == "failed" {
			out.Report = nil
		}
		save, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		tx, err := s.db.BeginTx(save, nil)
		if err != nil {
			return
		}
		defer tx.Rollback()
		if _, err := actorRole(save, tx, r.ActorID); err != nil {
			status, reason, out.Report = "failed", "发起人权限已撤销", nil
		}
		err = repository.ExecRows(save, tx, 1, `UPDATE investigations SET status=?,reason=?,record_json=?,finished_at=? WHERE id=? AND status='running'`, status, reason, encoded(out), time.Now().UnixMicro(), r.ID)
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		if err != nil {
			// 发布事务未能完成时保留步骤，防止迟到结果覆盖取消。
			s.db.ExecContext(save, "UPDATE investigations SET status='failed',reason='报告保存失败',finished_at=? WHERE id=? AND status='running'", time.Now().UnixMicro(), r.ID)
		}
	}()
	status, reason = s.investigate(ctx, r, out)
}
