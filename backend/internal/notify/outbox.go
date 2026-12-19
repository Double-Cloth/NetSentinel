package notify

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
)

// EnqueueAlert 仅在新告警的发布事务中调用。保留当时的配置版本和可发送文本。
func EnqueueAlert(ctx context.Context, tx *sql.Tx, alertID, datasetID string, f finding.Finding) error {
	// 先固定最新版本，再匹配范围，避免回退到符合条件的旧配置。
	var revision int64
	var origin string
	err := tx.QueryRowContext(ctx, `SELECT revision,public_origin FROM notification_configs
		WHERE revision=(SELECT max(revision) FROM notification_configs) AND enabled=1
		AND ? IN (SELECT value FROM json_each(severities))
		AND ? IN (SELECT value FROM json_each(detection_types))`, f.Severity, f.DetectionType).Scan(&revision, &origin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var host, name string
	if err := tx.QueryRowContext(ctx, `SELECT d.source_host,json_extract(r.spec_json,'$.name')
		FROM datasets d JOIN rule_versions r ON r.rule_id=? AND r.version=? WHERE d.id=?`, f.RuleID, f.RuleVersion, datasetID).Scan(&host, &name); err != nil {
		return err
	}
	message := alertMessage(alertID, origin, host, name, f)
	_, err = enqueue(ctx, tx, revision, alertID, message)
	return err
}

func enqueue(ctx context.Context, tx *sql.Tx, revision int64, alertID, message string) (string, error) {
	id, now := rand.Text(), time.Now().UnixMicro()
	err := repository.ExecRows(ctx, tx, 1, `INSERT INTO notification_deliveries(id,alert_id,config_revision,message,next_at,created_at,updated_at)
		VALUES(?,NULLIF(?,''),?,?,?,?,?)`, id, alertID, revision, message, now, now, now)
	return id, err
}

func alertMessage(id, origin, host, name string, f finding.Finding) string {
	summary := fmt.Sprintf("匹配 %d 次，阈值 %d 次", f.ActualCount, f.Threshold)
	switch f.DetectionType {
	case "distinct":
		summary = fmt.Sprintf("不同值 %d 个，阈值 %d 个", f.ActualDistinct, f.Threshold)
	case "sequence":
		summary = fmt.Sprintf("匹配 %d 条起始事件后出现结束事件", f.ActualCount)
	}
	detail := "告警 ID：" + id
	if origin != "" {
		detail = "查看告警：" + origin + "/alerts/" + id
	}
	return fmt.Sprintf("【%s告警】%s\n主机：%s\n%s：%s\n触发时间：%s UTC\n规则：%s v%d · NetSentinel\n%s",
		severityNames[f.Severity], strings.Join(strings.Fields(name), " "), host, detectionNames[f.DetectionType], summary,
		time.UnixMicro(f.TriggerTimeUS).UTC().Format("2006-01-02 15:04:05.999999"), f.RuleID, f.RuleVersion, detail)
}
