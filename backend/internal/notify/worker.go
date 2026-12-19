package notify

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

const leaseDuration = 30 * time.Second

type deliveryJob struct {
	id                    string
	attempt, cycleAttempt int
	credentials           credentials
	message               string
}

// Run 每秒至多处理一条投递，网络请求不占用数据库事务。
func (s *Service) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	keyFailure := false
	for ctx.Err() == nil {
		if s.aead == nil {
			// 无密钥的单机进程不会新增租约，回收重启前的在途记录后退出。
			var sending bool
			if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM notification_deliveries WHERE status='sending')").Scan(&sending); err == nil && !sending {
				return
			}
		}
		err := s.process(ctx)
		unavailable := errors.Is(err, ErrUnavailable)
		if err != nil && ctx.Err() == nil && !(keyFailure && unavailable) {
			logger.Warn("通知处理未完成", "error", err)
		}
		keyFailure = unavailable
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) process(ctx context.Context) error {
	job, err := s.claim(ctx)
	if err != nil || job.id == "" {
		return err
	}
	result := s.send(ctx, job.credentials, job.message, s.now())
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(finishCtx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := finishAttempt(finishCtx, tx, job, result, s.now()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) claim(ctx context.Context) (deliveryJob, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return deliveryJob{}, err
	}
	defer tx.Rollback()
	now := s.now()
	var expired deliveryJob
	err = tx.QueryRowContext(ctx, `SELECT id,attempts,cycle_attempts FROM notification_deliveries
		WHERE status='sending' AND lease_until<=? ORDER BY lease_until,id LIMIT 1`, now.UnixMicro()).
		Scan(&expired.id, &expired.attempt, &expired.cycleAttempt)
	switch {
	case err == nil:
		if err := finishAttempt(ctx, tx, expired, outcome{"LEASE_EXPIRED", true}, now); err != nil {
			return deliveryJob{}, err
		}
		return deliveryJob{}, tx.Commit()
	case !errors.Is(err, sql.ErrNoRows):
		return deliveryJob{}, err
	case s.aead == nil:
		return deliveryJob{}, nil
	}
	cfg, current, err := currentConfig(ctx, tx)
	if err != nil || !cfg.Enabled {
		return deliveryJob{}, err
	}

	var job deliveryJob
	var revision int64
	var sealed []byte
	err = tx.QueryRowContext(ctx, `SELECT d.id,d.attempts,d.cycle_attempts,d.config_revision,d.message,c.sealed
		FROM notification_deliveries d JOIN notification_configs c ON c.revision=d.config_revision
		WHERE d.status IN ('pending','retry_wait') AND d.next_at<=?
		ORDER BY d.next_at,d.created_at,d.id LIMIT 1`, now.UnixMicro()).
		Scan(&job.id, &job.attempt, &job.cycleAttempt, &revision, &job.message, &sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return deliveryJob{}, nil
	}
	if err != nil {
		return deliveryJob{}, err
	}
	job.credentials, err = s.open(revision, sealed)
	if err != nil {
		// 部署密钥整体不可用时保留队列。仅历史修订损坏时隔离该条，
		// 不替换投递目标，也不虚增网络尝试次数。
		if revision == cfg.Revision {
			return deliveryJob{}, err
		}
		if _, currentErr := s.open(cfg.Revision, current); currentErr != nil {
			return deliveryJob{}, currentErr
		}
		if err := repository.ExecRows(ctx, tx, 1, `UPDATE notification_deliveries SET status='dead',error_code='CONFIG_UNAVAILABLE',
			next_at=NULL,updated_at=?,row_version=row_version+1 WHERE id=? AND status IN ('pending','retry_wait')`, now.UnixMicro(), job.id); err != nil {
			return deliveryJob{}, err
		}
		return deliveryJob{}, tx.Commit()
	}
	result, err := tx.ExecContext(ctx, `UPDATE notification_deliveries SET status='sending',attempts=attempts+1,
		cycle_attempts=cycle_attempts+1,next_at=NULL,lease_until=?,updated_at=?,row_version=row_version+1
		WHERE id=? AND attempts=? AND status IN ('pending','retry_wait')`, now.Add(leaseDuration).UnixMicro(), now.UnixMicro(), job.id, job.attempt)
	if err != nil {
		return deliveryJob{}, err
	}
	n, err := result.RowsAffected()
	if err != nil || n == 0 {
		return deliveryJob{}, err
	}
	job.attempt++
	job.cycleAttempt++
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO notification_attempts(delivery_id,attempt_no,started_at) VALUES(?,?,?)`,
		job.id, job.attempt, now.UnixMicro()); err != nil {
		return deliveryJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return deliveryJob{}, err
	}
	return job, nil
}

func finishAttempt(ctx context.Context, tx *sql.Tx, job deliveryJob, result outcome, now time.Time) error {
	jitter := rand.N(time.Second)
	state, next := completeAttempt(job.cycleAttempt, result, now, jitter)
	row, err := tx.ExecContext(ctx, `UPDATE notification_deliveries SET status=?,error_code=?,next_at=?,lease_until=NULL,
		updated_at=?,row_version=row_version+1 WHERE id=? AND status='sending' AND attempts=?`,
		state, result.code, next, now.UnixMicro(), job.id, job.attempt)
	if err != nil {
		return err
	}
	n, err := row.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	row, err = tx.ExecContext(ctx, `UPDATE notification_attempts SET finished_at=?,error_code=?
		WHERE delivery_id=? AND attempt_no=? AND finished_at IS NULL`, now.UnixMicro(), result.code, job.id, job.attempt)
	if err != nil {
		return err
	}
	n, err = row.RowsAffected()
	if err == nil && n != 1 {
		return errors.New("通知投递尝试记录与租约不一致")
	}
	return err
}
