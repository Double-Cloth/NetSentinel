package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/backend/migrations"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

func oldStore(t *testing.T, names ...string) (*repository.Store, string) {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	store, err := repository.Open(ctx, filepath.Join(dir, "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := store.DB.Exec(`CREATE TABLE schema_migrations(name TEXT PRIMARY KEY, checksum TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		raw, err := migrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.DB.Exec(string(raw)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.DB.Exec(`INSERT INTO schema_migrations VALUES(?,?,1)`, name, hash(raw)); err != nil {
			t.Fatal(err)
		}
	}
	return store, dir
}

func TestUpgradeDatasetDatabasePreservesSnapshots(t *testing.T) {
	ctx := context.Background()
	store, dir := oldStore(t, "0001_identity.sql", "0002_datasets.sql")
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('admin','admin','synthetic','admin',0); INSERT INTO sessions VALUES('synthetic-session','admin',100,0)`); err != nil {
		t.Fatal(err)
	}
	datasets, err := dataset.NewService(store.DB, dir)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	imported, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "old-input")
	if err != nil {
		t.Fatal(err)
	}
	if store.Ready(ctx) == nil {
		t.Fatal("旧库不能错误就绪")
	}
	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := datasets.Get(ctx, imported.Dataset.ID)
	if err != nil || after.Digest != imported.Dataset.Digest || after.ValidLines != 5 {
		t.Fatal("升级改变既有快照", after, err)
	}
	for line := int64(1); line <= 5; line++ {
		if _, err := datasets.RawLine(ctx, after.ID, line); err != nil {
			t.Fatal("升级丢失原文", err)
		}
	}
	if count(t, store, "users") != 1 || count(t, store, "sessions") != 1 || count(t, store, "events") != 5 {
		t.Fatal("升级丢失既有数据")
	}
	service, err := NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	task, err := service.Create(ctx, "admin", "upgrade", "upgrade-key", after.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	task, err = service.Task(ctx, task.ID)
	if err != nil || task.Status != "succeeded" || task.NewAlerts != 1 {
		t.Fatal(task, err)
	}
}

func TestUpgradeAlertActionsPreservesExistingDisposition(t *testing.T) {
	ctx := t.Context()
	store, dir := oldStore(t, "0001_identity.sql", "0002_datasets.sql", "0003_analysis.sql", "0004_collection.sql", "0005_rule_lifecycle.sql", "0006_sandbox.sql")
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('admin','admin','synthetic','admin',0)`); err != nil {
		t.Fatal(err)
	}
	service, err := NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	// 旧库尚无主机规则表，使用当时默认启用的单规则生成迁移前的告警。
	fixed := seededRule(t, store)
	datasets, err := dataset.NewService(store.DB, dir, func(ctx context.Context, tx *sql.Tx, d dataset.Dataset) error {
		_, err := service.enqueue(ctx, tx, "", "automatic", "old-alert", service.snapshot(d, []rule.Snapshot{fixed}), d.ValidLines)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	importSSH(t, datasets, "ssh_r001_hit.log")
	// 0006 尚无通知模块，用空视图为当前发布逻辑模拟未配置，升级前移除。
	if _, err := store.DB.Exec(`CREATE VIEW notification_configs(revision,public_origin,enabled,severities,detection_types) AS SELECT 0,'',0,'[]','[]' WHERE 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := service.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("DROP VIEW notification_configs"); err != nil {
		t.Fatal(err)
	}
	alerts, err := service.Alerts(ctx, Filter{Limit: 25})
	if err != nil || len(alerts.Items) != 1 {
		t.Fatal(alerts, err)
	}
	id := alerts.Items[0].ID
	if _, err := store.DB.Exec(`UPDATE alerts SET status='closed',assignee_id='admin',row_version=4 WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	before, err := service.Alert(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	after, err := service.Alert(ctx, id)
	if err != nil || after.Status != before.Status || after.AssigneeID != before.AssigneeID || after.RowVersion != before.RowVersion || after.Finding.ResultDigest != before.Finding.ResultDigest {
		t.Fatal("迁移覆盖已有处置", after, err)
	}
	history, err := service.AlertActions(ctx, id, 25, 0)
	if err != nil || len(history.Items) != 0 {
		t.Fatal("迁移虚构处置历史", history, err)
	}
	comment, err := service.ActOnAlert(ctx, "admin", "upgrade-comment", "upgrade-comment", id, Disposition{Action: "comment", RowVersion: 4, Reason: "升级后的实际补充"})
	if err != nil || comment.RowVersion != 5 || comment.FromStatus != "closed" || comment.ToStatus != "closed" {
		t.Fatal(comment, err)
	}
}

func TestUpgradeV01QueuedTaskAndAutomaticIdentity(t *testing.T) {
	ctx := t.Context()
	store, dir := oldStore(t, "0001_identity.sql", "0002_datasets.sql", "0003_analysis.sql", "0004_collection.sql")
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('admin','admin','synthetic','admin',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewService(ctx, store.DB); err != nil {
		t.Fatal(err)
	}
	datasets, err := dataset.NewService(store.DB, dir)
	if err != nil {
		t.Fatal(err)
	}
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	fixed, err := json.Marshal(seededRule(t, store))
	if err != nil {
		t.Fatal(err)
	}
	options := engine.DefaultOptions()
	options.MaxEvents, options.MaxFindings, options.MaxEvidenceRefs = 100000, 2000, 20000
	budget, err := json.Marshal(options)
	if err != nil {
		t.Fatal(err)
	}
	// 按 v0.1 的单规则字段和顺序写入旧队列，独立于当前任务序列化实现。
	raw := fmt.Sprintf(`{"dataset_id":%q,"dataset_digest":%q,"parser_version":%q,"rule":%s,"engine_build":"previous-build","ordering_version":"event-time-line-v1","run_options":%s}`,
		d.ID, d.Digest, d.ParserVersion, fixed, budget)
	oldHash := hash([]byte(raw))
	if _, err := store.DB.Exec(`INSERT INTO analysis_tasks(id,dataset_id,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events) VALUES('old-task',?,'automatic',1,'old-request',?,?,?)`, d.ID, raw, oldHash, d.ValidLines); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO analysis_intents VALUES(?,?,'old-task')`, d.ID, hash(fixed)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO analysis_tasks(id,dataset_id,created_by,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events)
		SELECT 'old-manual',dataset_id,'admin','manual',2,'old-manual-request',snapshot_json,snapshot_hash,total_events FROM analysis_tasks WHERE id='old-task'`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO idempotency_records VALUES('admin','analysis.create','old-manual-key',?,'old-manual')`, hash([]byte(d.ID))); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	service, err := NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	datasets, err = dataset.NewService(store.DB, dir, service.EnqueueReady)
	if err != nil {
		t.Fatal(err)
	}
	importSSH(t, datasets, "ssh_r001_hit.log")
	if count(t, store, "analysis_intents") != 1 || count(t, store, "analysis_tasks") != 2 {
		t.Fatal("升级前后的相同输入未复用旧自动意图")
	}
	if _, err := service.SetRuleEnabled(ctx, "R-001", false, 1, "admin", "disable"); err != nil {
		t.Fatal(err)
	}
	for _, refs := range [][]RuleRef{nil, {{"R-001", 1}}} {
		retry, err := service.Create(ctx, "admin", "retry-manual", "old-manual-key", d.ID, "", refs...)
		if err != nil || retry.ID != "old-manual" {
			t.Fatal("升级前的创建请求无法幂等重试", retry, err)
		}
	}
	for range 2 {
		if worked, err := service.processNext(ctx); !worked || err != nil {
			t.Fatal(worked, err)
		}
	}
	rerun, err := service.Create(ctx, "admin", "rerun", "rerun-legacy", "", "old-task")
	if err != nil || rerun.SnapshotHash != oldHash {
		t.Fatal("重跑升级前任务的快照发生变化", rerun, err)
	}
	if _, err := service.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	finished, err := service.Task(ctx, rerun.ID)
	if err != nil || finished.Status != "succeeded" || finished.NewAlerts != 0 || finished.ReusedAlerts != 1 {
		t.Fatal("升级前快照未复用同一告警指纹", finished, err)
	}
}

func TestUpgradeQueuedSourcePrefix(t *testing.T) {
	ctx := t.Context()
	store, dir := oldStore(t, "0001_identity.sql", "0002_datasets.sql", "0003_analysis.sql", "0004_collection.sql",
		"0005_rule_lifecycle.sql", "0006_sandbox.sql", "0007_alert_actions.sql", "0008_registration.sql",
		"0009_registration_settings.sql", "0010_notification_outbox.sql")
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('admin','admin','synthetic','admin',0)`); err != nil {
		t.Fatal(err)
	}
	if _, err := NewService(ctx, store.DB); err != nil {
		t.Fatal(err)
	}
	datasets, err := dataset.NewService(store.DB, dir)
	if err != nil {
		t.Fatal(err)
	}
	replaySource(t, store.DB, "replay")
	first := publishReplayBatch(t, datasets, "replay", "g1", 0, 1, []byte(strings.Repeat(replayLine, 4)))
	d := publishReplayBatch(t, datasets, "replay", "g1", first.Batch.EndOffset, 5, []byte(replayLine))
	// 使用迁移前的字段顺序和范围，不能依赖当前 SourceScope 的序列化。
	fixed, err := json.Marshal(seededRule(t, store))
	if err != nil {
		t.Fatal(err)
	}
	options := engine.DefaultOptions()
	options.MaxEvents, options.MaxFindings, options.MaxEvidenceRefs = 100000, 2000, 20000
	budget, err := json.Marshal(options)
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf(`{"dataset_id":%q,"dataset_digest":%q,"parser_version":%q,"rule":%s,"engine_build":"previous-build","ordering_version":"event-time-source-offset-v2","run_options":%s,"source_scope":{"source_id":"replay","generation":"g1","end_offset":%d}}`,
		d.ID, d.Digest, d.ParserVersion, fixed, budget, d.Batch.EndOffset)
	oldHash := hash([]byte(raw))
	if _, err := store.DB.Exec(`INSERT INTO analysis_tasks(id,dataset_id,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events)
		VALUES('queued',?,'automatic',1,'old-request',?,?,5)`, d.ID, raw, oldHash); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, store, "collection_generations") != 0 {
		t.Fatal("升级不应推断历史交接")
	}
	if _, err := store.DB.Exec(`INSERT INTO collection_generations VALUES
		('replay','g1',0,NULL,NULL,NULL),('replay','g2',1,'g1',?,?)`, d.Batch.EndOffset, hash([]byte(strings.Repeat(replayLine, 5)))); err != nil {
		t.Fatal(err)
	}
	publishReplayBatch(t, datasets, "replay", "g2", 0, 1, []byte(replayLine))
	service, err := NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	if worked, err := service.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	rerun, err := service.Create(ctx, "admin", "rerun", "rerun-v2", "", "queued")
	if err != nil || rerun.SnapshotHash != oldHash || rerun.TotalEvents != 5 {
		t.Fatal("旧代次重跑范围或摘要改变", rerun, err)
	}
	if worked, err := service.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	task, err := service.Task(ctx, rerun.ID)
	if err != nil || task.Status != "succeeded" || task.ReusedAlerts != 1 || task.NewAlerts != 0 || count(t, store, "alerts") != 1 {
		t.Fatal(task, err)
	}
}
