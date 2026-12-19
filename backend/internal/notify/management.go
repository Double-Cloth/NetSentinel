package notify

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

var commandKey = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

type Delivery struct {
	ID             string `json:"id"`
	AlertID        string `json:"alert_id,omitempty"`
	Channel        string `json:"channel"`
	Status         State  `json:"status"`
	ConfigRevision int64  `json:"config_revision"`
	Attempts       int    `json:"attempts"`
	CycleAttempts  int    `json:"cycle_attempts"`
	NextAt         *int64 `json:"next_at_us"`
	ErrorCode      string `json:"error_code,omitempty"`
	CreatedAt      int64  `json:"created_at_us"`
	UpdatedAt      int64  `json:"updated_at_us"`
	RowVersion     int64  `json:"row_version"`
}

type Attempt struct {
	Number     int    `json:"attempt_no"`
	StartedAt  int64  `json:"started_at_us"`
	FinishedAt *int64 `json:"finished_at_us"`
	ErrorCode  string `json:"error_code,omitempty"`
}

type RetryInput struct {
	RowVersion int64  `json:"row_version"`
	Reason     string `json:"reason"`
}

const deliveryColumns = `id,COALESCE(alert_id,''),channel,status,config_revision,attempts,cycle_attempts,
	next_at,error_code,created_at,updated_at,row_version`

type scanner interface{ Scan(...any) error }

func scanDelivery(row scanner) (Delivery, error) {
	var d Delivery
	err := row.Scan(&d.ID, &d.AlertID, &d.Channel, &d.Status, &d.ConfigRevision, &d.Attempts, &d.CycleAttempts,
		&d.NextAt, &d.ErrorCode, &d.CreatedAt, &d.UpdatedAt, &d.RowVersion)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return d, err
}

func (s *Service) Deliveries(ctx context.Context, status State, alertID string, limit, offset int) (pagination.Page[Delivery], error) {
	page := pagination.New[Delivery](limit, offset)
	if !pagination.Valid(limit, offset) || len(alertID) > 128 ||
		(status != "" && !slices.Contains([]State{Pending, Sending, Sent, RetryWait, Dead}, status)) {
		return page, ErrInput
	}
	// 可选条件只在有值时加入，按告警查询时 SQLite 可使用 (alert_id, channel) 唯一索引。
	query := "SELECT " + deliveryColumns + " FROM notification_deliveries WHERE 1=1"
	var args []any
	if alertID != "" {
		query += " AND alert_id=?"
		args = append(args, alertID)
	}
	if status != "" {
		query += " AND status=?"
		args = append(args, status)
	}
	args = append(args, limit+1, offset)
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY created_at DESC,id LIMIT ? OFFSET ?", args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		d, err := scanDelivery(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, d)
	}
	return page, rows.Err()
}

func (s *Service) Attempts(ctx context.Context, id string, limit, offset int) (pagination.Page[Attempt], error) {
	page := pagination.New[Attempt](limit, offset)
	if id == "" || len(id) > 128 || !pagination.Valid(limit, offset) {
		return page, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notification_deliveries WHERE id=?)`, id).Scan(&exists); err != nil {
		return page, err
	}
	if !exists {
		return page, ErrNotFound
	}
	rows, err := tx.QueryContext(ctx, `SELECT attempt_no,started_at,finished_at,error_code FROM notification_attempts
		WHERE delivery_id=? ORDER BY attempt_no DESC LIMIT ? OFFSET ?`, id, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		var a Attempt
		if err := rows.Scan(&a.Number, &a.StartedAt, &a.FinishedAt, &a.ErrorCode); err != nil {
			return page, err
		}
		page.Items = append(page.Items, a)
	}
	return page, rows.Err()
}

func (s *Service) TestDelivery(ctx context.Context, actor, requestID, key string, revision int64) (Delivery, error) {
	if revision < 1 {
		return Delivery{}, ErrInput
	}
	return s.command(ctx, actor, "test", key, revision, func(tx *sql.Tx, cfg Config) (string, error) {
		if revision != cfg.Revision {
			return "", ErrConflict
		}
		message := fmt.Sprintf("【NetSentinel 通知测试】此群已收到机器人测试消息，无需处置。\n配置版本：v%d\n告警级别：%s\n检测类型：%s\n提交时间：%s UTC",
			revision, selectionText(cfg.Severities, severityNames), selectionText(cfg.DetectionTypes, detectionNames), s.now().UTC().Format(time.DateTime))
		id, err := enqueue(ctx, tx, revision, "", message)
		if err != nil {
			return "", err
		}
		return id, audit(ctx, tx, actor, "notification.test", "notification_delivery", id, requestID,
			map[string]int64{"revision": revision})
	})
}

func (s *Service) Retry(ctx context.Context, actor, requestID, key, id string, in RetryInput) (Delivery, error) {
	// 审计只接收明确的理由代码，防止把手工粘贴的凭据写入审计。
	if id == "" || len(id) > 128 || in.RowVersion < 1 ||
		!slices.Contains([]string{"remote_recovered", "configuration_verified", "operator_recheck"}, in.Reason) {
		return Delivery{}, ErrInput
	}
	input := struct {
		ID string
		RetryInput
	}{id, in}
	return s.command(ctx, actor, "retry", key, input, func(tx *sql.Tx, cfg Config) (string, error) {
		current, err := scanDelivery(tx.QueryRowContext(ctx, `SELECT `+deliveryColumns+` FROM notification_deliveries WHERE id=?`, id))
		if err != nil {
			return "", err
		}
		if current.Status != Dead || current.RowVersion != in.RowVersion {
			return "", ErrConflict
		}
		if current.ConfigRevision != cfg.Revision {
			var sealed []byte
			if err := tx.QueryRowContext(ctx, "SELECT sealed FROM notification_configs WHERE revision=?", current.ConfigRevision).Scan(&sealed); err != nil {
				return "", err
			}
			if _, err := s.open(current.ConfigRevision, sealed); err != nil {
				return "", err
			}
		}
		now := s.now().UnixMicro()
		if err := repository.ExecRows(ctx, tx, 1, `UPDATE notification_deliveries SET status='pending',cycle_attempts=0,error_code='',
			next_at=?,updated_at=?,row_version=row_version+1 WHERE id=?`, now, now, id); err != nil {
			return "", err
		}
		return id, audit(ctx, tx, actor, "notification.retry", "notification_delivery", id, requestID,
			map[string]any{"reason": in.Reason, "row_version": in.RowVersion + 1, "previous_attempts": current.Attempts})
	})
}

func (s *Service) command(ctx context.Context, actor, operation, key string, input any, enqueue func(*sql.Tx, Config) (string, error)) (Delivery, error) {
	if !commandKey.MatchString(key) {
		return Delivery{}, ErrInput
	}
	if s.aead == nil {
		return Delivery{}, ErrUnavailable
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return Delivery{}, err
	}
	digest := sha256.Sum256(raw)
	requestHash := hex.EncodeToString(digest[:])
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Delivery{}, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return Delivery{}, err
	}
	var oldHash string
	var id string
	err = tx.QueryRowContext(ctx, `SELECT request_hash,delivery_id FROM notification_commands WHERE actor_id=? AND operation=? AND key=?`,
		actor, operation, key).Scan(&oldHash, &id)
	if err == nil {
		if oldHash != requestHash {
			return Delivery{}, ErrConflict
		}
		return scanDelivery(tx.QueryRowContext(ctx, `SELECT `+deliveryColumns+` FROM notification_deliveries WHERE id=?`, id))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, err
	}
	cfg, sealed, err := currentConfig(ctx, tx)
	if err != nil {
		return Delivery{}, err
	}
	if !cfg.Enabled {
		return Delivery{}, ErrDisabled
	}
	if _, err := s.open(cfg.Revision, sealed); err != nil {
		return Delivery{}, err
	}
	id, err = enqueue(tx, cfg)
	if err != nil {
		return Delivery{}, err
	}
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO notification_commands VALUES(?,?,?,?,?)`, actor, operation, key, requestHash, id); err != nil {
		return Delivery{}, err
	}
	delivery, err := scanDelivery(tx.QueryRowContext(ctx, `SELECT `+deliveryColumns+` FROM notification_deliveries WHERE id=?`, id))
	if err != nil {
		return Delivery{}, err
	}
	return delivery, tx.Commit()
}

func selectionText(values []string, names map[string]string) string {
	labels := make([]string, len(values))
	for i, v := range values {
		labels[i] = names[v]
	}
	return strings.Join(labels, "、")
}
