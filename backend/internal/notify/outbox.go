package notify

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
)

// EnqueueAlert 仅在新告警的发布事务中调用。保留当时的配置版本和可发送文本。
func EnqueueAlert(ctx context.Context, tx *sql.Tx, alertID, datasetID string, f finding.Finding) error {
	if f.Severity != "high" && f.Severity != "critical" {
		return nil
	}
	var revision int64
	var enabled bool
	var origin string
	err := tx.QueryRowContext(ctx, `SELECT revision,enabled,public_origin FROM notification_configs ORDER BY revision DESC LIMIT 1`).
		Scan(&revision, &enabled, &origin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil || !enabled {
		return err
	}
	var host string
	if err := tx.QueryRowContext(ctx, `SELECT source_host FROM datasets WHERE id=?`, datasetID).Scan(&host); err != nil {
		return err
	}
	message := fmt.Sprintf("NetSentinel 告警 %s\n规则：%s v%d · 严重性：%s\n主机：%s · 时间：%s\n匹配事件：%d\n详情：%s/alerts/%s",
		alertID, f.RuleID, f.RuleVersion, f.Severity, host, time.UnixMicro(f.TriggerTimeUS).UTC().Format(time.RFC3339Nano), f.ActualCount, origin, alertID)
	_, err = enqueue(ctx, tx, revision, alertID, message)
	return err
}

func enqueue(ctx context.Context, tx *sql.Tx, revision int64, alertID, message string) (string, error) {
	id, now := rand.Text(), time.Now().UnixMicro()
	err := repository.ExecRows(ctx, tx, 1, `INSERT INTO notification_deliveries(id,alert_id,config_revision,message,next_at,created_at,updated_at)
		VALUES(?,NULLIF(?,''),?,?,?,?,?)`, id, alertID, revision, message, now, now, now)
	return id, err
}
