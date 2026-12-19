package analysis

import (
	"errors"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
)

func TestPurgeAnalysisAndAlertHistory(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := datasets.PreviewPurge(ctx, "admin"); !errors.Is(err, dataset.ErrPurgeBusy) {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "trial", "trial-key", d.ID, builtinSpec); err != nil {
		t.Fatal(err)
	}
	if _, err := datasets.PreviewPurge(ctx, "admin"); !errors.Is(err, dataset.ErrPurgeBusy) {
		t.Fatal(err)
	}
	if worked, err := s.processSandbox(ctx); !worked || err != nil {
		t.Fatal(err)
	}
	before, err := datasets.PreviewPurge(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	var alertID string
	if err := store.DB.QueryRow("SELECT id FROM alerts").Scan(&alertID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "admin", "claim", "claim-key", alertID, Disposition{Action: "claim", RowVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := datasets.Purge(ctx, before.Revision, "admin", "stale"); !errors.Is(err, dataset.ErrPurgeChanged) {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO notification_configs(revision,enabled,sealed,has_webhook,has_secret,public_origin) VALUES (1,0,X'00',0,0,'');
 INSERT INTO notification_deliveries(id,alert_id,config_revision,message,status,lease_until,created_at,updated_at)
 SELECT 'alert',id,1,'synthetic','sending',100,0,0 FROM alerts;
 INSERT INTO notification_deliveries(id,config_revision,message,status,created_at,updated_at) VALUES ('test',1,'test','sent',0,0);
 INSERT INTO notification_attempts VALUES ('alert',1,0,NULL,'');
 INSERT INTO notification_commands VALUES ('admin','retry','retry-key','hash','alert')`); err != nil {
		t.Fatal(err)
	}
	if _, err := datasets.PreviewPurge(ctx, "admin"); !errors.Is(err, dataset.ErrPurgeBusy) {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("UPDATE notification_deliveries SET status='pending',lease_until=NULL,next_at=10 WHERE id='alert'"); err != nil {
		t.Fatal(err)
	}
	scope, err := datasets.PreviewPurge(ctx, "admin")
	if err != nil || scope.Alerts != 1 || scope.Tasks != 1 || scope.Sandboxes != 1 || scope.Actions != 1 || scope.Deliveries != 1 {
		t.Fatal(scope, err)
	}
	if err := datasets.Delete(ctx, d.ID, "admin", "delete"); err != nil {
		t.Fatal(err)
	}
	audits := count(t, store, "audit_logs")
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_purge BEFORE DELETE ON datasets BEGIN SELECT RAISE(ABORT,'故障注入'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := datasets.Purge(ctx, scope.Revision, "admin", "rollback"); err == nil || count(t, store, "alerts") != 1 || count(t, store, "audit_logs") != audits {
		t.Fatal("清除失败必须原子回滚", err)
	}
	if _, err := datasets.RawLine(ctx, d.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("DROP TRIGGER reject_purge"); err != nil {
		t.Fatal(err)
	}
	page, err := s.Tasks(ctx, Filter{Limit: 10})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	auto := page.Items[0]
	if err := s.ManageTask(ctx, auto.ID, auto.RowVersion, "", true, "admin", "hide"); err != nil {
		t.Fatal(err)
	}
	replay, err := s.Create(ctx, "analyst", "rerun", "rerun-key", "", auto.ID)
	if err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(err)
	}
	if _, err := datasets.Purge(ctx, scope.Revision, "admin", "stale-tasks"); !errors.Is(err, dataset.ErrPurgeChanged) {
		t.Fatal(err)
	}
	scope, err = datasets.PreviewPurge(ctx, "admin")
	if err != nil || scope.Tasks != 2 {
		t.Fatal(scope, err)
	}
	audits = count(t, store, "audit_logs")
	cleared, err := datasets.Purge(ctx, scope.Revision, "admin", "purge")
	if err != nil || cleared.CleanupPending || cleared.PurgeScope != scope {
		t.Fatal(cleared, err)
	}
	if page, err := s.Tasks(ctx, Filter{Limit: 10}); err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	for _, id := range []string{auto.ID, replay.ID} {
		if _, err := s.Task(ctx, id); !errors.Is(err, ErrNotFound) {
			t.Fatal(id, err)
		}
	}
	for _, table := range []string{"datasets", "source_files", "raw_lines", "events", "dataset_deletions", "analysis_tasks", "analysis_intents", "task_findings", "idempotency_records", "task_alerts", "alerts", "alert_actions", "alert_evidence", "sandbox_tasks", "notification_commands", "notification_attempts", "log_purge_commands"} {
		if count(t, store, table) != 0 {
			t.Fatal(table)
		}
	}
	if count(t, store, "audit_logs") != audits+1 || count(t, store, "users") != 3 || count(t, store, "notification_configs") != 1 || count(t, store, "notification_deliveries WHERE id='test'") != 1 {
		t.Fatal("应保留账号、审计、独立通知测试和设置")
	}
	importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := store.DB.Exec("DELETE FROM events"); err == nil {
		t.Fatal("清除后仍须保护不可变事件")
	}
	if worked, err := s.processNext(ctx); !worked || err != nil || count(t, store, "alerts") != 1 {
		t.Fatal(err)
	}
}
