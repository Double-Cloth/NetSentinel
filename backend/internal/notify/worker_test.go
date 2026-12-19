package notify

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func notificationFixture(t testing.TB) (*Service, *repository.Store) {
	t.Helper()
	store, err := repository.Open(t.Context(), filepath.Join(t.TempDir(), "notify.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES
		('admin','admin','synthetic','admin',0),('analyst','analyst','synthetic','analyst',0)`); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(store.DB, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), "https://netsentinel.example")
	if err != nil {
		t.Fatal(err)
	}
	return s, store
}

func updateConfig(t testing.TB, s *Service, revision int64, enabled bool, hook, secret string) Config {
	t.Helper()
	cfg, err := s.UpdateConfig(t.Context(), "admin", "synthetic", ConfigUpdate{Revision: &revision, Enabled: &enabled, Webhook: hook, Secret: secret})
	if err != nil || cfg.Revision != revision+1 {
		t.Fatal(cfg, err)
	}
	return cfg
}

func seedDelivery(t *testing.T, store *repository.Store, revision int64) string {
	t.Helper()
	tx, err := store.DB.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	id, err := enqueue(t.Context(), tx, revision, "", "合成通知")
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestConfigVersionAndRedaction(t *testing.T) {
	s, store := notificationFixture(t)
	cfg := updateConfig(t, s, 0, true, syntheticWebhook, "synthetic-key")
	raw, err := json.Marshal(cfg)
	if err != nil || !cfg.Configured || !cfg.SecretConfigured || !cfg.KeyAvailable || strings.Contains(string(raw), "synthetic") {
		t.Fatal("响应暴露配置", string(raw), err)
	}
	raw = nil
	if err := store.DB.QueryRow(`SELECT sealed FROM notification_configs WHERE revision=1`).Scan(&raw); err != nil ||
		bytes.Contains(raw, []byte("synthetic")) {
		t.Fatal("凭据未加密", err)
	}
	var audit string
	if err := store.DB.QueryRow(`SELECT change_json FROM audit_logs WHERE action='notification.config'`).Scan(&audit); err != nil ||
		strings.Contains(audit, "synthetic") || strings.Contains(audit, "https://") {
		t.Fatal("审计暴露配置", audit, err)
	}
	if _, err := s.open(2, raw); !errors.Is(err, ErrUnavailable) {
		t.Fatal("不同版本不得解密", err)
	}
	old := int64(0)
	on := true
	if _, err := s.UpdateConfig(t.Context(), "admin", "stale", ConfigUpdate{Revision: &old, Enabled: &on}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.UpdateConfig(t.Context(), "analyst", "denied", ConfigUpdate{Revision: &old, Enabled: &on}); !errors.Is(err, ErrPermission) {
		t.Fatal(err)
	}
	cfg = updateConfig(t, s, 1, false, "", "")
	if cfg.Enabled || !cfg.SecretConfigured {
		t.Fatal("停用应保留凭据", cfg)
	}
	rev := cfg.Revision
	cfg, err = s.UpdateConfig(t.Context(), "admin", "clear", ConfigUpdate{Revision: &rev, Enabled: &on, ClearSecret: true})
	if err != nil || cfg.SecretConfigured || !cfg.Configured {
		t.Fatal(cfg, err)
	}
}

func TestWrongDeploymentKeyPausesQueue(t *testing.T) {
	s, store := notificationFixture(t)
	ctx := t.Context()
	updateConfig(t, s, 0, true, syntheticWebhook, "")
	id := seedDelivery(t, store, 1)
	updateConfig(t, s, 1, true, syntheticWebhook+"-new", "")
	restored, err := NewService(store.DB, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)), s.origin)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := restored.Config(ctx)
	if err != nil || cfg.KeyAvailable || !cfg.Configured {
		t.Fatalf("错误密钥被标记可用 %+v %v", cfg, err)
	}
	if _, err := restored.claim(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal("部署密钥异常时应暂停领取", err)
	}
	d, err := scanDelivery(store.DB.QueryRow("SELECT "+deliveryColumns+" FROM notification_deliveries WHERE id=?", id))
	if err != nil || d.Status != Pending || d.Attempts != 0 || d.RowVersion != 1 {
		t.Fatal("密钥恢复前不应消耗尝试次数或更改状态", d, err)
	}
	if job, err := s.claim(ctx); err != nil || job.id != id {
		t.Fatal("恢复后应继续原队列", err)
	}
}

func TestUnreadableHistoricalConfigDoesNotBlockQueue(t *testing.T) {
	s, store := notificationFixture(t)
	ctx := t.Context()
	updateConfig(t, s, 0, true, syntheticWebhook, "")
	old := seedDelivery(t, store, 1)
	updateConfig(t, s, 1, true, syntheticWebhook+"-new", "")
	current := seedDelivery(t, store, 2)
	// 仅在临时库模拟历史配置损坏，固定首条投递的顺序。
	if _, err := store.DB.Exec(`UPDATE notification_configs SET sealed=x'01' WHERE revision=1;
		UPDATE notification_deliveries SET next_at=0 WHERE config_revision=1`); err != nil {
		t.Fatal(err)
	}
	calls := 0
	s.send = func(_ context.Context, c credentials, _ string, _ time.Time) outcome {
		calls++
		if c.Webhook != syntheticWebhook+"-new" {
			t.Fatal("使用了错误的配置")
		}
		return outcome{}
	}
	for range 2 {
		if err := s.process(ctx); err != nil {
			t.Fatal(err)
		}
	}
	read := func(id string) Delivery {
		d, err := scanDelivery(store.DB.QueryRow("SELECT "+deliveryColumns+" FROM notification_deliveries WHERE id=?", id))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	failed := read(old)
	if calls != 1 || failed.Status != Dead || failed.ErrorCode != "CONFIG_UNAVAILABLE" || failed.Attempts != 0 || read(current).Status != Sent {
		t.Fatal(calls, failed, read(current))
	}
	if _, err := s.Retry(ctx, "admin", "retry", "retry-old", old, RetryInput{failed.RowVersion, "configuration_verified"}); !errors.Is(err, ErrUnavailable) {
		t.Fatal("无法读取原配置时不应受理重投", err)
	}
	if read(old).RowVersion != failed.RowVersion {
		t.Fatal("未受理的重投修改了记录")
	}
}

func TestWorkerPausesAndExhaustsPinnedDelivery(t *testing.T) {
	s, store := notificationFixture(t)
	ctx := t.Context()
	updateConfig(t, s, 0, true, syntheticWebhook, "synthetic-key")
	id := seedDelivery(t, store, 1)
	now := time.Now().Add(time.Second)
	s.now = func() time.Time { return now }
	calls := 0
	s.send = func(_ context.Context, c credentials, message string, _ time.Time) outcome {
		calls++
		if c.Webhook != syntheticWebhook || c.Secret != "synthetic-key" || message != "合成通知" {
			t.Fatal("投递配置或正文发生变化")
		}
		return outcome{"TIMEOUT", true}
	}
	updateConfig(t, s, 1, false, "", "")
	if err := s.process(ctx); err != nil || calls != 0 {
		t.Fatal("停用期间不得发出通知", calls, err)
	}
	updateConfig(t, s, 2, true, syntheticWebhook+"-replacement", "different-key")
	for i := 1; i <= maxAttempts; i++ {
		if err := s.process(ctx); err != nil || calls != i {
			t.Fatal(calls, err)
		}
		var status State
		var attempts int
		var code string
		var next sql.NullInt64
		err := store.DB.QueryRow(`SELECT status,attempts,error_code,next_at FROM notification_deliveries WHERE id=?`, id).
			Scan(&status, &attempts, &code, &next)
		if err != nil || attempts != i || code != "TIMEOUT" {
			t.Fatal(status, attempts, code, err)
		}
		if i == maxAttempts {
			if status != Dead || next.Valid {
				t.Fatal(status, next)
			}
			break
		}
		if status != RetryWait || !next.Valid || next.Int64 < now.Add(retryDelays[i-1]).UnixMicro() ||
			next.Int64 > now.Add(retryDelays[i-1]+time.Second).UnixMicro() {
			t.Fatal(status, next)
		}
		if err := s.process(ctx); err != nil || calls != i {
			t.Fatal("不得提前重试", calls, err)
		}
		now = time.UnixMicro(next.Int64)
	}
	if err := s.process(ctx); err != nil || calls != maxAttempts {
		t.Fatal("超限后仍重试", calls, err)
	}
	var recorded int
	if err := store.DB.QueryRow(`SELECT count(*) FROM notification_attempts WHERE delivery_id=? AND error_code='TIMEOUT' AND finished_at IS NOT NULL`, id).Scan(&recorded); err != nil || recorded != maxAttempts {
		t.Fatal(recorded, err)
	}
	retried, err := s.Retry(ctx, "admin", "manual-retry", "manual-retry", id,
		RetryInput{RowVersion: int64(1 + maxAttempts*2), Reason: "remote_recovered"})
	if err != nil || retried.CycleAttempts != 0 || retried.Attempts != maxAttempts {
		t.Fatal(retried, err)
	}
	s.send = func(context.Context, credentials, string, time.Time) outcome { return outcome{} }
	if err := s.process(ctx); err != nil {
		t.Fatal(err)
	}
	var status State
	var attemptNo, cycle int
	if err := store.DB.QueryRow(`SELECT d.status,MAX(a.attempt_no),d.cycle_attempts FROM notification_deliveries d
		JOIN notification_attempts a ON a.delivery_id=d.id WHERE d.id=? GROUP BY d.id`, id).Scan(&status, &attemptNo, &cycle); err != nil || status != Sent || attemptNo != maxAttempts+1 || cycle != 1 {
		t.Fatal("人工重投未延续尝试序号", status, attemptNo, cycle, err)
	}
}

func TestLeaseRecoveryWithoutKey(t *testing.T) {
	s, store := notificationFixture(t)
	ctx := t.Context()
	updateConfig(t, s, 0, true, syntheticWebhook, "")
	id := seedDelivery(t, store, 1)
	now := time.Now().Add(time.Second)
	s.now = func() time.Time { return now }
	if job, err := s.claim(ctx); err != nil || job.id != id {
		t.Fatal(job.id, err)
	}
	restarted, err := NewService(store.DB, "", s.origin)
	if err != nil {
		t.Fatal(err)
	}
	restarted.now = func() time.Time { return now.Add(leaseDuration) }
	if err := restarted.process(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if job, err := restarted.claim(ctx); err != nil || job.id != "" {
		t.Fatal("无密钥时不能领取新任务", job.id, err)
	}
	d, err := scanDelivery(store.DB.QueryRow("SELECT "+deliveryColumns+" FROM notification_deliveries WHERE id=?", id))
	if err != nil || d.Status != RetryWait || d.ErrorCode != "LEASE_EXPIRED" || d.Attempts != 1 {
		t.Fatal("无密钥时也应回收已过期的发送租约", d, err)
	}
}

func TestLeaseRecoveryFencesOldCompletion(t *testing.T) {
	s, store := notificationFixture(t)
	ctx := t.Context()
	updateConfig(t, s, 0, true, syntheticWebhook, "")
	id := seedDelivery(t, store, 1)
	now := time.Now().Add(time.Second)
	s.now = func() time.Time { return now }
	old, err := s.claim(ctx)
	if err != nil || old.id != id || old.attempt != 1 {
		t.Fatal(old.id, err)
	}
	if another, err := s.claim(ctx); err != nil || another.id != "" {
		t.Fatal("活租约被重复领取", another.id, err)
	}
	now = now.Add(leaseDuration)
	if err := s.process(ctx); err != nil {
		t.Fatal(err)
	}
	now = now.Add(6 * time.Second)
	next, err := s.claim(ctx)
	if err != nil || next.id != id || next.attempt != 2 {
		t.Fatal("租约过期未重试", next.id, err)
	}
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := finishAttempt(ctx, tx, old, outcome{}, now); err != nil {
		t.Fatal(err)
	}
	if err := finishAttempt(ctx, tx, next, outcome{}, now); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var status State
	var code string
	if err := store.DB.QueryRow(`SELECT d.status,a.error_code FROM notification_deliveries d JOIN notification_attempts a ON d.id=a.delivery_id WHERE d.id=? AND a.attempt_no=1`, id).
		Scan(&status, &code); err != nil || status != Sent || code != "LEASE_EXPIRED" {
		t.Fatal(status, code, err)
	}
}

// 大量测试投递不关联告警，查看没有投递记录的告警也应走 alert_id 索引。
func BenchmarkDeliveriesByAlert(b *testing.B) {
	s, store := notificationFixture(b)
	updateConfig(b, s, 0, true, syntheticWebhook, "")
	_, err := store.DB.Exec(`WITH RECURSIVE ids(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM ids WHERE n<10000)
        INSERT INTO notification_deliveries(id,config_revision,message,status,created_at,updated_at)
        SELECT printf('fixture-%d',n),1,'synthetic','sent',n,n FROM ids`)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		page, err := s.Deliveries(b.Context(), "", "no-delivery", 25, 0)
		if err != nil || len(page.Items) != 0 || page.HasMore {
			b.Fatal(page, err)
		}
	}
}

func TestNotificationScope(t *testing.T) {
	s, store := notificationFixture(t)
	cfg := updateConfig(t, s, 0, true, syntheticWebhook, "synthetic-key")
	for _, scope := range []Scope{{Severities: []string{}}, {Severities: []string{"high", "high"}}, {DetectionTypes: []string{"other"}}} {
		if _, err := s.UpdateConfig(t.Context(), "admin", "test", ConfigUpdate{Revision: &cfg.Revision, Enabled: &cfg.Enabled, Scope: scope}); !errors.Is(err, ErrInput) {
			t.Fatal(err)
		}
	}
	_, err := s.UpdateConfig(t.Context(), "admin", "test", ConfigUpdate{Revision: &cfg.Revision, Enabled: &cfg.Enabled, Scope: Scope{[]string{"low"}, []string{"distinct"}}})
	if err != nil {
		t.Fatal(err)
	}
	cfg = updateConfig(t, s, 2, true, "", "")
	if !cfg.SecretConfigured || !cfg.Configured {
		t.Fatal("更改范围丢失凭据")
	}
	d, err := s.TestDelivery(t.Context(), "admin", "test", "scope-test", cfg.Revision)
	if err != nil {
		t.Fatal(err)
	}
	var msg string
	if err := store.DB.QueryRow("SELECT message FROM notification_deliveries WHERE id=?", d.ID).Scan(&msg); err != nil || !strings.Contains(msg, "低危") || !strings.Contains(msg, "去重统计") || strings.Contains(msg, "synthetic") {
		t.Fatal(msg, err)
	}
}
