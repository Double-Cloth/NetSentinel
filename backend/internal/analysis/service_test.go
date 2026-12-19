package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

func setup(t testing.TB) (*Service, *dataset.Service, *repository.Store) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	store, err := repository.Open(ctx, filepath.Join(dir, "analysis.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"admin", "analyst", "auditor"} {
		if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES(?,?,'synthetic',?,0)`, role, role, role); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	datasets, err := dataset.NewService(store.DB, dir, s.EnqueueReady)
	if err != nil {
		t.Fatal(err)
	}
	return s, datasets, store
}

func importSSH(t *testing.T, datasets *dataset.Service, name string) dataset.Dataset {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/logs/" + name)
	if err != nil {
		t.Fatal(err)
	}
	result, err := datasets.Import(context.Background(), dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "synthetic-import")
	if err != nil {
		t.Fatal(err)
	}
	return result.Dataset
}

func count(t *testing.T, store *repository.Store, table string) int {
	t.Helper()
	var result int
	if err := store.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&result); err != nil {
		t.Fatal(err)
	}
	return result
}

func seededRule(t *testing.T, store *repository.Store) rule.Snapshot {
	t.Helper()
	var entry rule.Snapshot
	var raw string
	err := store.DB.QueryRow(`SELECT spec_json,version,spec_hash,engine_semantics_version FROM rule_versions WHERE rule_id='R-001' AND version=1`).
		Scan(&raw, &entry.Version, &entry.SpecHash, &entry.SemanticsVersion)
	if err != nil {
		t.Fatal(err)
	}
	entry.Spec = json.RawMessage(raw)
	return entry
}

func TestDeletedDatasetRetainsHistoryOnly(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_delete_audit BEFORE INSERT ON audit_logs
 WHEN NEW.action='dataset.delete' BEGIN SELECT RAISE(ABORT,'audit failed'); END`); err != nil {
		t.Fatal(err)
	}
	if err := datasets.Delete(ctx, d.ID, "admin", "failed-delete"); err == nil || count(t, store, "active_datasets") != 1 {
		t.Fatal("审计失败应回滚删除", err)
	}
	if _, err := store.DB.Exec("DROP TRIGGER reject_delete_audit"); err != nil {
		t.Fatal(err)
	}
	if err := datasets.Delete(ctx, d.ID, "admin", "delete"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "analyst", "manual", "deleted-manual", d.ID, ""); !errors.Is(err, ErrNotFound) {
		t.Fatal("不应允许新复核", err)
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "sandbox", "deleted-sandbox", d.ID, builtinSpec); !errors.Is(err, ErrNotFound) {
		t.Fatal("不应允许新沙箱", err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	summary, err := s.Summary(ctx, nil, nil)
	if err != nil || summary.Datasets != 0 || summary.Alerts != 1 {
		t.Fatal(summary, err)
	}
	tasks, err := s.Tasks(ctx, Filter{Limit: 25})
	if err != nil || len(tasks.Items) != 1 {
		t.Fatal(tasks, err)
	}
	if _, err := s.Create(ctx, "analyst", "rerun", "deleted-rerun", "", tasks.Items[0].ID); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil || count(t, store, "alerts") != 1 {
		t.Fatal("重跑应复用原告警", err)
	}
}

func TestAutomaticAnalysisAndReplay(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := context.Background()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	importSSH(t, datasets, "ssh_r001_hit.log")
	if count(t, store, "analysis_tasks") != 1 || count(t, store, "analysis_intents") != 1 {
		t.Fatal("重复补录不能重复调度")
	}
	// 构建号不参与自动意图身份，更新构建后复用同一输入仍只有一条意图。
	s.build = "another-build"
	importSSH(t, datasets, "ssh_r001_hit.log")
	if count(t, store, "analysis_tasks") != 1 {
		t.Fatal("构建变更导致重复自动意图")
	}
	fixture, err := os.ReadFile("../../../engine/testdata/rules/R-001.json")
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := rule.Compile(rule.Snapshot{Spec: fixture, SemanticsVersion: rule.SemanticsVersion})
	if err != nil || compiled.Config().SpecHash != seededRule(t, store).SpecHash {
		t.Fatal("固定发布版偏离既有 R-001", err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	tasks, err := s.Tasks(ctx, Filter{Limit: 25})
	if err != nil || len(tasks.Items) != 1 || tasks.Items[0].Status != "succeeded" || tasks.Items[0].NewAlerts != 1 || tasks.Items[0].ProcessedEvents != 5 {
		t.Fatal(tasks, err)
	}
	original := tasks.Items[0]
	alerts, err := s.Alerts(ctx, Filter{Limit: 25, IP: "192.0.2.10"})
	if err != nil || len(alerts.Items) != 1 {
		t.Fatal(alerts, err)
	}
	alert := alerts.Items[0]
	if alert.Finding.ActualCount != 5 || alert.Finding.Threshold != 5 || len(alert.Finding.Evidence) != 5 || alert.Finding.SemanticsVersion != "1.0.0" {
		t.Fatal(alert)
	}
	evidence, err := s.Evidence(ctx, alert.ID, Filter{Limit: 2})
	if err != nil || len(evidence.Items) != 2 || !evidence.HasMore {
		t.Fatal(evidence, err)
	}
	for _, e := range alert.Finding.Evidence {
		raw, err := datasets.RawLine(ctx, d.ID, e.RawRef.LineNo)
		if err != nil || raw.RawHash != e.RawRef.RawHash {
			t.Fatal("证据原文校验失败", err)
		}
	}
	manual, err := s.Create(ctx, "analyst", "manual", "manual-key-1", d.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.Create(ctx, "analyst", "duplicate", "manual-key-1", d.ID, "")
	if err != nil || again.ID != manual.ID {
		t.Fatal("幂等请求产生不同任务", err)
	}
	if _, err := s.Create(ctx, "analyst", "conflict", "manual-key-1", "other", ""); !errors.Is(err, ErrConflict) {
		t.Fatal("幂等冲突未拒绝", err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if _, err := store.DB.Exec(`UPDATE alerts SET status='false_positive',assignee_id='analyst',row_version=2 WHERE id=?`, alert.ID); err != nil {
		t.Fatal(err)
	}
	rerun, err := s.Create(ctx, "analyst", "rerun", "rerun-key-1", "", original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rerun.SnapshotHash != original.SnapshotHash {
		t.Fatal("重跑必须保留完整快照")
	}
	if _, err := s.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	rerun, err = s.Task(ctx, rerun.ID)
	if err != nil || rerun.NewAlerts != 0 || rerun.ReusedAlerts != 1 {
		t.Fatal(rerun, err)
	}
	after, err := s.Alert(ctx, alert.ID)
	if err != nil || after.Status != "false_positive" || after.AssigneeID != "analyst" || after.RowVersion != 2 || after.Finding.ResultDigest != alert.Finding.ResultDigest {
		t.Fatal("重跑覆盖处置或历史证据", after, err)
	}
	if count(t, store, "alerts") != 1 || count(t, store, "alert_evidence") != 5 || count(t, store, "task_alerts") != 3 || count(t, store, "task_findings") != 0 {
		t.Fatal("正式结果或暂存计数错误")
	}
	for _, statement := range []string{`UPDATE analysis_tasks SET snapshot_json='{}'`, `UPDATE rule_versions SET spec_json='{}'`, `UPDATE alerts SET payload_json='{}'`, `DELETE FROM alert_evidence`} {
		if _, err := store.DB.Exec(statement); err == nil {
			t.Fatal("不可变快照/证据保护失效", statement)
		}
	}
}

func TestInterruptedPublicationAfterFailedWriteback(t *testing.T) {
	ctx := t.Context()
	s, datasets, store := setup(t)
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	tasks, err := s.Tasks(ctx, Filter{DatasetID: d.ID, Limit: 1})
	if err != nil || len(tasks.Items) != 1 {
		t.Fatal(tasks, err)
	}
	id := tasks.Items[0].ID
	// 发布事务的最后一步和随后独立的失败审计均被拒绝，模拟存储持续异常。
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_cleanup BEFORE DELETE ON task_findings
		BEGIN SELECT RAISE(ABORT,'cleanup failed'); END;
		CREATE TRIGGER reject_failed_audit BEFORE INSERT ON audit_logs WHEN NEW.action='analysis.failed'
		BEGIN SELECT RAISE(ABORT,'audit failed'); END`); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err == nil || !strings.Contains(err.Error(), "audit failed") || !strings.Contains(err.Error(), "cleanup failed") {
		t.Fatal("应保留失败写回和发布错误", worked, err)
	}
	checkInterrupted := func() {
		t.Helper()
		task, err := s.Task(ctx, id)
		if err != nil || task.Status != "committing" || count(t, store, "task_findings") != 1 {
			t.Fatal(task, err)
		}
		for _, table := range []string{"alerts", "alert_evidence", "task_alerts"} {
			if count(t, store, table) != 0 {
				t.Fatalf("发布回滚后 %s 仍有结果", table)
			}
		}
	}
	checkInterrupted()
	if err := s.Recover(ctx); err == nil || !strings.Contains(err.Error(), "cleanup failed") {
		t.Fatal("恢复未报告清理失败", err)
	}
	checkInterrupted()
	if _, err := store.DB.Exec("DROP TRIGGER reject_cleanup"); err != nil {
		t.Fatal(err)
	}
	// 恢复也必须原子提交。审计仍不可写时，保留原状态与暂存以便再次恢复。
	if err := s.Recover(ctx); err == nil || !strings.Contains(err.Error(), "audit failed") {
		t.Fatal("恢复未报告审计失败", err)
	}
	checkInterrupted()
	if _, err := store.DB.Exec("DROP TRIGGER reject_failed_audit"); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	failed, err := s.Task(ctx, id)
	if err != nil || failed.ErrorCode != "PROCESS_INTERRUPTED" || failed.Status != "failed" || count(t, store, "task_findings") != 0 {
		t.Fatal(failed, err)
	}
	var failures, successes int
	if err := store.DB.QueryRow(`SELECT count(*) FILTER (WHERE action='analysis.failed'),
		count(*) FILTER (WHERE action='analysis.succeeded') FROM audit_logs WHERE object_id=?`, id).Scan(&failures, &successes); err != nil || failures != 1 || successes != 0 {
		t.Fatal("中断任务应仅留一次失败审计", failures, successes, err)
	}
	replay, err := s.Create(ctx, "analyst", "replay", "replay-interrupted", "", id)
	if err != nil || replay.SnapshotHash != failed.SnapshotHash {
		t.Fatal(replay, err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if count(t, store, "alerts") != 1 || count(t, store, "alert_evidence") != 5 || count(t, store, "task_alerts") != 1 {
		t.Fatal("恢复后重跑应只发布一条告警和五条证据")
	}
}

func TestPublicationFailureRecoveryAndInconsistency(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := context.Background()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_publish BEFORE INSERT ON audit_logs WHEN NEW.action='analysis.succeeded' BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err == nil {
		t.Fatal("注入提交失败未生效")
	}
	tasks, err := s.Tasks(ctx, Filter{Limit: 25})
	if err != nil {
		t.Fatal(err)
	}
	failed := tasks.Items[0]
	if failed.Status != "failed" || failed.Phase != "committing" || failed.ErrorCode != "RESULT_COMMIT_FAILED" {
		t.Fatal(failed)
	}
	if count(t, store, "alerts") != 0 || count(t, store, "alert_evidence") != 0 || count(t, store, "task_alerts") != 0 || count(t, store, "task_findings") != 1 {
		t.Fatal("失败事务泄露部分正式结果")
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_publish`); err != nil {
		t.Fatal(err)
	}
	rerun, err := s.Create(ctx, "admin", "retry", "recovery-key", "", failed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := s.Task(ctx, rerun.ID)
	if err != nil || result.Status != "succeeded" || result.NewAlerts != 1 {
		t.Fatal(result, err)
	}
	if _, err := store.DB.Exec(`CREATE TRIGGER alter_staging AFTER INSERT ON task_findings BEGIN UPDATE task_findings SET payload_json=json_set(payload_json,'$.result_digest','different') WHERE task_id=NEW.task_id; END`); err != nil {
		t.Fatal(err)
	}
	conflicting, err := s.Create(ctx, "admin", "inconsistent", "inconsistent-key", d.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.processNext(ctx); !errors.Is(err, errInconsistent) {
		t.Fatal("摘要差异未拒绝", err)
	}
	conflicting, err = s.Task(ctx, conflicting.ID)
	if err != nil || conflicting.ErrorCode != "RESULT_INCONSISTENT" || count(t, store, "alerts") != 1 || count(t, store, "task_alerts") != 1 {
		t.Fatal(conflicting, err)
	}
}

func TestPublishedFindingKeepsExactIntegers(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	const value = "9223372036854775807"
	spec := []byte(`{"schema_version":1,"rule_id":"bytes","name":"响应字节去重","source":"nginx","type":"distinct","severity":"low","group_by":["http.status"],"window_seconds":30,"threshold":1,"distinct_field":"http.bytes_sent","where":{"field":"kind","op":"eq","value":"http.access"}}`)
	draft, err := s.SaveDraft(ctx, "bytes", 0, spec, "admin", "bytes-draft")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, "bytes", draft.Revision, draft.RowVersion, "admin", "bytes-publish"); err != nil {
		t.Fatal(err)
	}
	log := `192.0.2.1 - - [30/Nov/2026:10:00:00 +0000] "GET / HTTP/1.1" 200 ` + value + ` "-" "synthetic"`
	if _, err := datasets.Import(ctx, dataset.Input{Format: "nginx_combined", SourceHost: "nginx"}, []byte(log+"\n"), "admin", "bytes-import"); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	var raw string
	if err := store.DB.QueryRow(`SELECT payload_json FROM alerts`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"unique_values":[`+value+`]`) {
		t.Fatal("发布时改写了引擎整数", raw)
	}
	page, err := s.Alerts(ctx, Filter{Limit: 1})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	f := page.Items[0].Finding
	fingerprint, digest := f.Fingerprint, f.ResultDigest
	if err := f.Seal(); err != nil || f.Fingerprint != fingerprint || f.ResultDigest != digest {
		t.Fatal("查询返回的值无法复现引擎指纹或摘要", err)
	}
}

func TestInvalidStagedFindingRollsBackFirstPublication(t *testing.T) {
	for _, tc := range []struct{ name, change string }{
		{"暂存摘要不一致", `result_digest='different'`},
		{"解释与摘要不一致", `payload_json=json_set(payload_json,'$.actual_count',123)`},
		{"证据越过数据集", `payload_json=json_set(payload_json,'$.evidence[4].event_id',
			(SELECT id FROM events WHERE dataset_id != (SELECT dataset_id FROM analysis_tasks WHERE id=NEW.task_id) LIMIT 1))`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, datasets, store := setup(t)
			ctx := t.Context()
			importSSH(t, datasets, "ssh_r001_no_hit.log")
			if worked, err := s.processNext(ctx); !worked || err != nil {
				t.Fatal(worked, err)
			}
			if _, err := store.DB.Exec(`CREATE TRIGGER alter_staging AFTER INSERT ON task_findings BEGIN
				UPDATE task_findings SET ` + tc.change + ` WHERE task_id=NEW.task_id AND fingerprint=NEW.fingerprint; END`); err != nil {
				t.Fatal(err)
			}
			d := importSSH(t, datasets, "ssh_r001_hit.log")
			if _, err := s.processNext(ctx); !errors.Is(err, errInconsistent) {
				t.Fatal("新告警接受了不一致的暂存结果", err)
			}
			page, err := s.Tasks(ctx, Filter{Limit: 1, DatasetID: d.ID})
			if err != nil || len(page.Items) != 1 || page.Items[0].ErrorCode != "RESULT_INCONSISTENT" {
				t.Fatal(page, err)
			}
			for _, table := range []string{"alerts", "alert_evidence", "task_alerts"} {
				if count(t, store, table) != 0 {
					t.Fatal("发布回滚后仍有正式记录", table)
				}
			}
		})
	}
}

func TestImportIntentRollbackAndRestart(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := context.Background()
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_import BEFORE INSERT ON audit_logs WHEN NEW.action='dataset.import' BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "failure"); err == nil {
		t.Fatal("注入补录失败未生效")
	}
	for _, table := range []string{"datasets", "events", "analysis_intents", "analysis_tasks"} {
		if count(t, store, table) != 0 {
			t.Fatal("补录回滚遗留分析意图", table)
		}
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_import`); err != nil {
		t.Fatal(err)
	}
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	queued, err := s.Create(ctx, "admin", "queued", "queued-key", d.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	var interrupted string
	if err := store.DB.QueryRow(`SELECT id FROM analysis_tasks WHERE origin='automatic'`).Scan(&interrupted); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE analysis_tasks SET status='running',phase='detecting' WHERE id=?`, interrupted); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO task_findings VALUES(?,'synthetic','synthetic','{}')`, interrupted); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	failed, err := restarted.Task(ctx, interrupted)
	if err != nil || failed.Status != "failed" || failed.ErrorCode != "PROCESS_INTERRUPTED" || count(t, store, "task_findings") != 0 {
		t.Fatal(failed, err)
	}
	if _, err := restarted.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	finished, err := restarted.Task(ctx, queued.ID)
	if err != nil || finished.Status != "succeeded" {
		t.Fatal(finished, err)
	}
}

func TestPartialRunQuotaAndPermissions(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := context.Background()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := s.Create(ctx, "auditor", "denied", "permission-key", d.ID, ""); !errors.Is(err, ErrPermission) {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "analyst", "invalid", "bad", d.ID, ""); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE users SET enabled=0 WHERE id='analyst'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "analyst", "disabled", "disabled-key", d.ID, ""); !errors.Is(err, ErrPermission) {
		t.Fatal(err)
	}
	nginx, err := datasets.Import(ctx, dataset.Input{Format: "nginx_combined", SourceHost: "nginx"}, []byte(`192.0.2.1 - - [30/Nov/2026:10:00:00 +0000] "GET / HTTP/1.1" 200 1 "-" "synthetic"`+"\n"), "admin", "nginx")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "admin", "nginx", "nginx-key", nginx.Dataset.ID, ""); !errors.Is(err, ErrNoMatchingRules) {
		t.Fatal("来源不兼容未拒绝", err)
	}
	if count(t, store, "analysis_tasks") != 1 {
		t.Fatal("Nginx 不应自动运行 SSH 规则")
	}
	if _, err := s.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	// 输入配额失败保存实际统计，正式结果保持原值。
	snapshot := s.snapshot(d, []rule.Snapshot{seededRule(t, store)})
	snapshot.Options.MaxEvents = 4
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.enqueue(ctx, tx, "admin", "manual", "quota", snapshot, d.ValidLines)
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.processNext(ctx); err == nil {
		t.Fatal("配额失败未传播")
	}
	failed, err := s.Task(ctx, id)
	if err != nil || failed.Status != "failed" || failed.ErrorCode != "ENGINE_RESOURCE_LIMIT" || failed.ProcessedEvents != 4 || count(t, store, "alerts") != 1 {
		t.Fatal(failed, err)
	}
	var stats map[string]any
	if json.Unmarshal(failed.Stats, &stats) != nil || stats["input_events"] != float64(4) {
		t.Fatal("失败统计丢失")
	}
	if _, err := s.Tasks(ctx, Filter{Limit: 0}); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	if _, err := s.Alerts(ctx, Filter{Limit: 25, IP: strings.Repeat("x", 65)}); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
}

func TestClaimTimeExcludesWaitingForImportConnection(t *testing.T) {
	s, datasets, store := setup(t)
	importSSH(t, datasets, "ssh_r001_hit.log")
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	// 在单连接上复现长批次尚未提交时 Worker 已就绪的情况。
	before := store.DB.Stats().WaitCount
	done := make(chan error, 1)
	go func() {
		_, err := s.processNext(ctx)
		done <- err
	}()
	for store.DB.Stats().WaitCount == before {
		if ctx.Err() != nil {
			t.Fatal("Worker 未等待数据库连接")
		}
		time.Sleep(time.Millisecond)
	}
	released := time.Now().UnixMicro()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var started int64
	if err := store.DB.QueryRow("SELECT started_at FROM analysis_tasks").Scan(&started); err != nil || started < released {
		t.Fatalf("领取时间早于释放连接 %d 微秒，%v", released-started, err)
	}
}

func TestInvalidSnapshotCannotPublishOrBlockNextTask(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := store.DB.Exec(`INSERT INTO analysis_tasks(id,dataset_id,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events)
		SELECT 'wrong-hash',dataset_id,origin,1,'first',snapshot_json,hex(zeroblob(32)),total_events FROM analysis_tasks`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO analysis_tasks(id,dataset_id,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events)
		VALUES('bad-type',?,'manual',2,'second','[]',?,?)`, d.ID, hash([]byte("[]")), d.ValidLines); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"wrong-hash", "bad-type"} {
		if worked, err := s.processNext(ctx); !worked || err == nil {
			t.Fatalf("应隔离损坏快照 %s %v %v", id, worked, err)
		}
		var status, code, request string
		err := store.DB.QueryRow(`SELECT t.status,t.error_code,l.request_id FROM analysis_tasks t
			JOIN audit_logs l ON l.object_id=t.id AND l.action='analysis.failed'
			WHERE t.id=? AND l.request_id=t.request_id`, id).Scan(&status, &code, &request)
		if err != nil || status != "failed" || code != "INPUT_SNAPSHOT_INVALID" || count(t, store, "alerts") != 0 {
			t.Fatal(status, code, err)
		}
		if _, err := s.Create(ctx, "admin", "retry", "retry-"+id, "", id); err == nil {
			t.Fatal("损坏快照不能用新摘要重跑")
		}
	}
	if worked, err := s.processNext(ctx); !worked || err != nil || count(t, store, "alerts") != 1 {
		t.Fatal("队首损坏不应阻塞正常任务", worked, err)
	}
	page, err := s.Tasks(ctx, Filter{Limit: 25})
	if err != nil || len(page.Items) != 3 {
		t.Fatal("损坏快照不应影响任务列表", err)
	}
	for _, item := range page.Items {
		if (item.Snapshot.DatasetID == "") != (item.ErrorCode == "INPUT_SNAPSHOT_INVALID") {
			t.Fatal("只能展示通过校验的快照", item.ID)
		}
	}
}

func TestPartialEngineRunDoesNotPublish(t *testing.T) {
	s, _, store := setup(t)
	ctx := context.Background()
	datasets, err := dataset.NewService(store.DB, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, raw...)
	imported, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "partial")
	if err != nil {
		t.Fatal(err)
	}
	snapshot := s.snapshot(imported.Dataset, []rule.Snapshot{seededRule(t, store)})
	snapshot.Options.MaxEvents = 6
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.enqueue(ctx, tx, "admin", "manual", "quota-partial", snapshot, imported.Dataset.ValidLines)
	if err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.processNext(ctx); err == nil {
		t.Fatal("部分检测后的失败未传播")
	}
	failed, err := s.Task(ctx, id)
	if err != nil || failed.ProcessedEvents != 6 || failed.ErrorCode != "ENGINE_RESOURCE_LIMIT" {
		t.Fatal(failed, err)
	}
	if count(t, store, "task_findings") != 1 || count(t, store, "alerts") != 0 || count(t, store, "alert_evidence") != 0 || count(t, store, "task_alerts") != 0 {
		t.Fatal("失败的部分检测泄露正式结果")
	}
}
