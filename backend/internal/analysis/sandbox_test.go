package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
)

func TestSandboxThreeDetectorsIsolationAndFormalParity(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	var raw []byte
	for i, user := range []string{"root", "root", "root", "root", "root", "admin", "guest", "root"} {
		message := "Failed password for"
		if i == 7 {
			message = "Accepted password for"
		}
		raw = fmt.Appendf(raw, "2026-11-26T02:00:%02dZ server-node-01 sshd[21001]: %s %s from 192.0.2.10 port 49101 ssh2\n", i, message, user)
	}
	input, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "sandbox-input")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"count", "distinct", "sequence"} {
		t.Run(kind, func(t *testing.T) {
			spec := bytes.ReplaceAll(builtinSpec, []byte("R-001"), []byte("SB-"+kind))
			if kind == "sequence" {
				spec, err = os.ReadFile("../../../engine/testdata/rules/R-003.json")
				if err != nil {
					t.Fatal(err)
				}
			} else if kind == "distinct" {
				var value map[string]any
				if err := json.Unmarshal(spec, &value); err != nil {
					t.Fatal(err)
				}
				value["type"], value["distinct_field"], value["threshold"] = "distinct", "user.name", 3
				value["group_by"] = []string{"source_host", "src_ip"}
				spec, err = json.Marshal(value)
				if err != nil {
					t.Fatal(err)
				}
			}
			before := map[string]int{}
			for _, table := range []string{"alerts", "alert_evidence", "analysis_tasks", "task_findings", "task_alerts", "rule_versions", "rule_drafts", "analysis_intents"} {
				before[table] = count(t, store, table)
			}
			task, err := s.CreateSandbox(ctx, "analyst", "sandbox-create", "sandbox-"+kind, input.Dataset.ID, spec)
			if err != nil || task.Status != "queued" || task.Snapshot.Rule.Version != 0 {
				t.Fatal(task, err)
			}
			if time.Duration(task.ExpiresAt-task.CreatedAt)*time.Microsecond != 24*time.Hour {
				t.Fatal("临时任务保留时间错误")
			}
			if worked, err := s.processSandbox(ctx); !worked || err != nil {
				t.Fatal(worked, err)
			}
			task, err = s.Sandbox(ctx, "analyst", task.ID)
			if err != nil || task.Status != "succeeded" || len(task.Findings) != 1 || task.Stats.InputEvents != 8 {
				t.Fatal(task, err)
			}
			for table, n := range before {
				if count(t, store, table) != n {
					t.Fatalf("沙箱改变正式表 %s", table)
				}
			}
			f := task.Findings[0]
			if f.RuleVersion != 0 || f.DetectionType != kind {
				t.Fatal(f)
			}
			if kind == "sequence" && (len(f.Evidence) != 6 || f.Evidence[0].StageID != "start" || f.Evidence[5].StageID != "finish") {
				t.Fatal("阶段证据缺失", f)
			}
			for _, e := range f.Evidence {
				line, err := datasets.RawLine(ctx, input.Dataset.ID, e.RawRef.LineNo)
				if err != nil || line.RawHash != e.RawRef.RawHash {
					t.Fatal("沙箱证据不能追溯原文", err)
				}
			}
			draft, err := s.SaveDraft(ctx, f.RuleID, 0, spec, "admin", "draft-after-sandbox")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.Publish(ctx, f.RuleID, draft.Revision, 0, "admin", "publish-after-sandbox"); err != nil {
				t.Fatal(err)
			}
			formal, err := s.Create(ctx, "analyst", "formal", "formal-"+kind, input.Dataset.ID, "", RuleRef{f.RuleID, 1})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.processNext(ctx); err != nil {
				t.Fatal(err)
			}
			alerts, err := s.Alerts(ctx, Filter{TaskID: formal.ID, Limit: 25})
			if err != nil || len(alerts.Items) != 1 {
				t.Fatal(alerts, err)
			}
			actual := alerts.Items[0].Finding
			actual.RuleVersion = 0
			if err := actual.Seal(); err != nil {
				t.Fatal(err)
			}
			if actual.ResultDigest != f.ResultDigest {
				t.Fatal("沙箱与正式分析结果不一致", actual, f)
			}
		})
	}
}

func TestSandboxIdempotencyOwnershipAndQueueLimit(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('other','other','synthetic','analyst',0)`); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{"auditor", "missing"} {
		if _, err := s.CreateSandbox(ctx, actor, "denied", "denied-key", d.ID, builtinSpec); !errors.Is(err, ErrPermission) {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "bad-key", "short", d.ID, builtinSpec); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "missing", "missing-key", "missing", builtinSpec); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	// 使用本身合法的 Nginx 规则核对来源不匹配。
	wrong, err := os.ReadFile("../../../engine/testdata/rules/R-002.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "mismatch", "mismatch-key", d.ID, wrong); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	ids := make(chan string, 2)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			task, err := s.CreateSandbox(ctx, "analyst", "duplicate", "same-key", d.ID, builtinSpec)
			ids <- task.ID
			errs <- err
		}()
	}
	first, second := <-ids, <-ids
	if e1, e2 := <-errs, <-errs; e1 != nil || e2 != nil || first != second {
		t.Fatal("并发幂等失败", e1, e2, first, second)
	}
	changed := bytes.Replace(builtinSpec, []byte(`"threshold": 5`), []byte(`"threshold": 6`), 1)
	if _, err := s.CreateSandbox(ctx, "analyst", "conflict", "same-key", d.ID, changed); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.Sandbox(ctx, "other", first); !errors.Is(err, ErrNotFound) {
		t.Fatal("其他分析员越权读取", err)
	}
	if _, err := s.Sandbox(ctx, "auditor", first); !errors.Is(err, ErrPermission) {
		t.Fatal(err)
	}
	if _, err := s.Sandbox(ctx, "admin", first); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := s.CreateSandbox(ctx, "analyst", "queue", fmt.Sprintf("queue-%08d", i), d.ID, builtinSpec); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "full", "queue-full", d.ID, builtinSpec); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE users SET enabled=0 WHERE id='analyst'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sandbox(ctx, "analyst", first); !errors.Is(err, ErrPermission) {
		t.Fatal("停用账户仍可访问", err)
	}
}

func TestSandboxClaimAndCompletionRequireStateChange(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	task, err := s.CreateSandbox(ctx, "analyst", "claim", "claim-key", d.ID, builtinSpec)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟条件更新未取得执行权，既不能执行也不能写入终态审计。
	if _, err := store.DB.Exec(`CREATE TRIGGER skip_claim BEFORE UPDATE ON sandbox_tasks
		WHEN NEW.status='running' BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	before := count(t, store, "audit_logs")
	if worked, err := s.processSandbox(ctx); err != nil || worked || count(t, store, "audit_logs") != before {
		t.Errorf("未领取却执行或记录了成功 %v %v", worked, err)
	}
	if _, err := store.DB.Exec("DROP TRIGGER skip_claim"); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processSandbox(ctx); err != nil || !worked {
		t.Fatal(worked, err)
	}
	if err := s.finishSandbox(ctx, task.ID, "failed", "SANDBOX_FAILED", nil, task.Stats); !errors.Is(err, ErrConflict) {
		t.Errorf("重复提交终态应冲突 %v", err)
	}
	if got, err := s.Sandbox(ctx, "analyst", task.ID); err != nil || got.Status != "succeeded" || count(t, store, "audit_logs") != before+1 {
		t.Fatal("每次试跑只应产生一次终态审计", got.Status, err)
	}
}

func TestSandboxSkippedCompletionReleasesSlot(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	task, err := s.CreateSandbox(ctx, "analyst", "skip", "skip-completion", d.ID, builtinSpec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`CREATE TRIGGER skip_success BEFORE UPDATE OF status ON sandbox_tasks
		WHEN NEW.status='succeeded' BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	before := count(t, store, "audit_logs")
	if worked, err := s.processSandbox(ctx); !worked || err == nil {
		t.Fatal("终态更新被跳过却未报告失败", worked, err)
	}
	got, err := s.Sandbox(ctx, "analyst", task.ID)
	if err != nil || got.Status != "failed" || got.ErrorCode != "SANDBOX_COMMIT_FAILED" || len(got.Findings) != 0 {
		t.Fatal("跳过完成更新后应清空结果并释放名额", got.Status, got.ErrorCode, err)
	}
	if count(t, store, "audit_logs") != before+1 {
		t.Fatal("只应提交一次失败审计")
	}
}

func TestSandboxDamagedSnapshotReleasesSlot(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := store.DB.Exec(`INSERT INTO sandbox_tasks(id,actor_id,dataset_id,idempotency_key,request_hash,request_id,snapshot_json,created_at,expires_at)
		VALUES('bad','analyst',?,'bad-snapshot','unused','first','[]',1,?)`, d.ID, time.Now().Add(time.Hour).UnixMicro()); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processSandbox(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	got, err := s.Sandbox(ctx, "admin", "bad")
	if err != nil || got.Status != "failed" || got.ErrorCode != "INPUT_SNAPSHOT_INVALID" || len(got.Findings) != 0 {
		t.Fatal(got.Status, got.ErrorCode, err)
	}
}

func TestSandboxExpiredRunningKey(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := store.DB.Exec(`INSERT INTO sandbox_tasks(id,actor_id,dataset_id,idempotency_key,request_hash,request_id,snapshot_json,status,created_at,expires_at)
		VALUES('expired','analyst',?,'expired-key','unused','first','{}','running',1,2)`, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "retry", "expired-key", d.ID, builtinSpec); !errors.Is(err, ErrConflict) {
		t.Fatalf("已过期但尚未完成的同键请求应返回冲突 %v", err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	if task, err := s.CreateSandbox(ctx, "analyst", "retry", "expired-key", d.ID, builtinSpec); err != nil || task.ID == "expired" {
		t.Fatal(task.ID, err)
	}
}

func TestSandboxFailureRecoveryExpiryAndAtomicAudit(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := context.Background()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	// 审计注入故障时，不得将已经计算的命中作为成功结果发布。
	raw := bytes.Replace(builtinSpec, []byte(`"threshold": 5`), []byte(`"threshold": 1`), 1)
	task, err := s.CreateSandbox(ctx, "analyst", "budget", "budget-key", d.ID, raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_sandbox_result BEFORE INSERT ON audit_logs WHEN NEW.action='sandbox.succeeded' BEGIN SELECT RAISE(ABORT,'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.processSandbox(ctx); err == nil {
		t.Fatal("模拟终态审计失败未被报告")
	}
	task, err = s.Sandbox(ctx, "analyst", task.ID)
	if err != nil || task.Status != "failed" || task.ErrorCode != "SANDBOX_COMMIT_FAILED" || len(task.Findings) != 0 {
		t.Fatal("失败泄露部分结果", task, err)
	}
	if count(t, store, "alerts") != 0 || count(t, store, "task_alerts") != 0 {
		t.Fatal("沙箱污染告警")
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_sandbox_result; CREATE TRIGGER reject_sandbox_create BEFORE INSERT ON audit_logs WHEN NEW.action='sandbox.create' BEGIN SELECT RAISE(ABORT,'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateSandbox(ctx, "analyst", "audit-fail", "audit-fail-key", d.ID, raw); err == nil {
		t.Fatal("创建审计失败却成功")
	}
	if count(t, store, "sandbox_tasks") != 1 {
		t.Fatal("创建未回滚")
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_sandbox_create`); err != nil {
		t.Fatal(err)
	}
	interrupted, err := s.CreateSandbox(ctx, "analyst", "interrupted", "interrupted-key", d.ID, raw)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := s.CreateSandbox(ctx, "analyst", "queued", "queued-key", d.ID, raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE sandbox_tasks SET status='running' WHERE id=?`, interrupted.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	interrupted, err = s.Sandbox(ctx, "analyst", interrupted.ID)
	if err != nil || interrupted.ErrorCode != "PROCESS_INTERRUPTED" || interrupted.Status != "failed" {
		t.Fatal(interrupted, err)
	}
	if _, err := s.processSandbox(ctx); err != nil {
		t.Fatal(err)
	}
	queued, err = s.Sandbox(ctx, "analyst", queued.ID)
	if err != nil || queued.Status != "succeeded" {
		t.Fatal("重启丢失排队任务", queued, err)
	}
	if _, err := store.DB.Exec(`INSERT INTO sandbox_tasks(id,actor_id,dataset_id,idempotency_key,request_hash,request_id,snapshot_json,created_at,expires_at) SELECT 'expired',actor_id,dataset_id,'expired-key',request_hash,request_id,snapshot_json,1,2 FROM sandbox_tasks WHERE id=?`, queued.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sandbox(ctx, "admin", "expired"); !errors.Is(err, ErrNotFound) {
		t.Fatal("过期结果仍可读", err)
	}
	if _, err := s.processSandbox(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := store.DB.QueryRow(`SELECT count(*) FROM sandbox_tasks WHERE id='expired'`).Scan(&n); err != nil || n != 0 {
		t.Fatal("过期数据未清理", err)
	}
}

func TestSandboxResourceFailureDiscardsPartialFindings(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	var raw []byte
	for i := 1; i <= 201; i++ {
		raw = fmt.Appendf(raw, "2026-11-26T02:00:00Z server-node-01 sshd[21001]: Failed password for root from 192.0.2.%d port 49101 ssh2\n", i)
	}
	input, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "resource-input")
	if err != nil {
		t.Fatal(err)
	}
	spec := bytes.Replace(builtinSpec, []byte(`"threshold": 5`), []byte(`"threshold": 1`), 1)
	task, err := s.CreateSandbox(ctx, "analyst", "resource", "resource-key", input.Dataset.ID, spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.processSandbox(ctx); err != nil {
		t.Fatal(err)
	}
	task, err = s.Sandbox(ctx, "analyst", task.ID)
	if err != nil || task.Status != "failed" || task.ErrorCode != "ENGINE_RESOURCE_LIMIT" || len(task.Findings) != 0 || task.Stats.Findings != 200 {
		t.Fatal(task, err)
	}
	if count(t, store, "alerts") != 0 || count(t, store, "task_findings") != 0 {
		t.Fatal("失败沙箱泄露正式结果")
	}
	// 不匹配时是成功的空结果，不能与资源失败混淆。
	nohit := bytes.Replace(builtinSpec, []byte(`"threshold": 5`), []byte(`"threshold": 6`), 1)
	task, err = s.CreateSandbox(ctx, "analyst", "nohit", "nohit-key", input.Dataset.ID, nohit)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.processSandbox(ctx); err != nil {
		t.Fatal(err)
	}
	task, err = s.Sandbox(ctx, "analyst", task.ID)
	if err != nil || task.Status != "succeeded" || len(task.Findings) != 0 || task.Stats.InputEvents != 201 {
		t.Fatal(task, err)
	}
}
