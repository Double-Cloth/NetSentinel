package collection

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func setupSFTPCollection(t *testing.T, dir, logfile, generation string) (*Service, *analysis.Service, entry) {
	t.Helper()
	ctx := t.Context()
	store, err := repository.Open(ctx, filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('admin','admin','synthetic','admin',0)`); err != nil {
		t.Fatal(err)
	}
	analyses, err := analysis.NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	datasets, err := dataset.NewService(store.DB, dir, analyses.EnqueueReady)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, logfile, nil)
	writeTestFile(t, generation, []byte("synthetic-1\n"))
	config := syntheticSFTP(t, dir, logfile, generation)
	service, err := NewService(store.DB, datasets, dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return service, analyses, config
}

func TestPurgeKeepsSFTPCursorAndRemoteFile(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	logfile := filepath.Join(dir, "ssh.log")
	s, _, config := setupSFTPCollection(t, dir, logfile, filepath.Join(dir, "generation"))
	// 两条无法解析的合成行无需启动分析 Worker，仍完整走采集发布与断点校验。
	raw := []byte("old\n")
	writeTestFile(t, logfile, raw)
	src, err := s.Create(ctx, config.Ref, Input{Name: "server-node-01", Format: "ssh_rfc3339", Interval: 30, Enabled: true}, "admin", "create", "create-test-1")
	if err != nil {
		t.Fatal(err)
	}
	run := func() Attempt {
		t.Helper()
		if _, err := s.Submit(ctx, src.ID, "retry", src.Version, "admin", "retry", "retry-test-1"); err != nil {
			t.Fatal(err)
		}
		j, err := s.claim(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.datasets.PreviewPurge(ctx, "admin"); !errors.Is(err, dataset.ErrPurgeBusy) {
			t.Fatal(err)
		}
		s.execute(ctx, j, slog.New(slog.NewTextHandler(io.Discard, nil)))
		a, err := s.Attempt(ctx, src.ID, j.Attempt.ID, false)
		if err != nil || a.BatchID == nil || a.Consumed != 4 {
			t.Fatal(a, err)
		}
		return a
	}
	first := run()
	scope, err := s.datasets.PreviewPurge(ctx, "admin")
	if err != nil || scope.Attempts != 1 || scope.Lines != 1 {
		t.Fatal(scope, err)
	}
	// 重试的幂等记录没有到尝试表的外键，必须避免清除后继续返回不存在的尝试。
	if _, err := s.db.Exec("CREATE TRIGGER skip_retry BEFORE DELETE ON collection_requests BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.datasets.Purge(ctx, scope.Revision, "admin", "incomplete"); err == nil {
		t.Fatal("重试记录残留仍提交了清除")
	}
	if _, err := s.datasets.RawLine(ctx, *first.BatchID, 1); err != nil {
		t.Fatal("清除失败应保留原文", err)
	}
	if _, err := s.db.Exec("DROP TRIGGER skip_retry"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.datasets.Purge(ctx, scope.Revision, "admin", "purge"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(logfile); err != nil || !bytes.Equal(got, raw) {
		t.Fatal("源文件有变化", err)
	}
	current, err := s.Get(ctx, src.ID)
	if err != nil || !current.Enabled || current.NextOffset != 4 || current.NextLine != 2 || current.Generation != "synthetic-1" {
		t.Fatal(current, err)
	}
	if _, err := s.Attempt(ctx, src.ID, first.ID, false); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	writeTestFile(t, logfile, append(raw, []byte("new\n")...))
	next := run()
	if line, err := s.datasets.RawLine(ctx, *next.BatchID, 2); err != nil || line.Text != "new\n" {
		t.Fatal(line, err)
	}
}

func TestCollectionRequiresCompleteLastBlock(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	logfile := filepath.Join(dir, "ssh.log")
	s, _, config := setupSFTPCollection(t, dir, logfile, filepath.Join(dir, "generation"))
	now := time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	input := Input{Name: "lab", Format: "ssh_rfc3339", Interval: 30, Enabled: true}
	src, err := s.Create(ctx, config.Ref, input, "admin", "create", "create-block")
	if err != nil {
		t.Fatal(err)
	}
	// 第 65 条事件和最后一条忽略行都位于第二个写入块。
	line := []byte("2026-11-26T10:00:00Z lab sshd[1]: Failed password for root from 192.0.2.10 port 22 ssh2\n")
	raw := append(bytes.Repeat(line, 65), '\n')
	writeTestFile(t, logfile, raw)
	run := func() Attempt {
		t.Helper()
		j, err := s.claim(ctx)
		if err != nil || j.Source.ID != src.ID {
			t.Fatal(j.Attempt, err)
		}
		s.execute(ctx, j, slog.New(slog.NewTextHandler(io.Discard, nil)))
		attempt, err := s.Attempt(ctx, src.ID, j.Attempt.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		return attempt
	}
	for _, condition := range []string{"raw_lines WHEN NEW.line_no=66", "events WHEN NEW.event_index=65", "audit_logs WHEN NEW.result='success'"} {
		if _, err := s.db.Exec("CREATE TRIGGER skip_last BEFORE INSERT ON " + condition + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
			t.Fatal(err)
		}
		failed := run()
		if failed.Error == nil || failed.Error.Code != "SOURCE_COMMIT_FAILED" || failed.BatchID != nil || failed.Consumed != 0 {
			t.Fatal("末块少写仍发布了采集结果", condition, failed)
		}
		current, err := s.Get(ctx, src.ID)
		if err != nil || current.NextOffset != 0 || current.NextLine != 1 || current.Generation != "" || current.LastSuccess != nil {
			t.Fatal("少写推进了断点", current, err)
		}
		for _, table := range []string{"datasets", "source_files", "raw_lines", "events", "collection_batches", "analysis_tasks", "analysis_intents"} {
			var n int
			if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
				t.Fatal(table, n, err)
			}
		}
		if files, err := os.ReadDir(filepath.Join(dir, "raw")); err != nil || len(files) != 0 {
			t.Fatal("失败后残留原文", files, err)
		}
		if _, err := s.db.Exec("DROP TRIGGER skip_last"); err != nil {
			t.Fatal(err)
		}
		now = now.Add(30 * time.Second)
	}
	done := run()
	if done.Status != "succeeded" || done.BatchID == nil || done.Valid != 65 || done.Ignored != 1 || done.Consumed != int64(len(raw)) {
		t.Fatal("重试未完整消费", done)
	}
	if last, err := s.datasets.RawLine(ctx, *done.BatchID, 66); err != nil || last.Text != "\n" {
		t.Fatal("末行丢失", last, err)
	}
	now = now.Add(30 * time.Second)
	if empty := run(); empty.Status != "succeeded" || empty.BatchID != nil || empty.Consumed != 0 {
		t.Fatal("重复消费", empty)
	}
}

func TestDeleteSourcePreservesHistoryAndReleasesBinding(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	logfile := filepath.Join(dir, "ssh.log")
	s, _, config := setupSFTPCollection(t, dir, logfile, filepath.Join(dir, "generation"))
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, logfile, raw)
	input := Input{Name: "server-node-01", Format: "ssh_rfc3339", Interval: 30, Enabled: true}
	src, err := s.Create(ctx, config.Ref, input, "admin", "create", "create-before-delete")
	if err != nil {
		t.Fatal(err)
	}
	remove := func() error { return s.Delete(ctx, src.ID, src.Version, "admin", "delete") }
	if _, err := s.Submit(ctx, src.ID, "retry", src.Version, "admin", "retry", "retry-before-delete"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(remove(), ErrBusy) {
		t.Fatal("不能删除等待采集的主机")
	}
	j, err := s.claim(ctx)
	if err != nil || !errors.Is(remove(), ErrBusy) {
		t.Fatal("不能删除正在采集的主机", err)
	}
	s.execute(ctx, j, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for range 2 {
		if err := remove(); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := s.db.QueryRow("SELECT count(*) FROM audit_logs WHERE action='source.delete' AND object_id=?", src.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	history, err := s.Get(ctx, src.ID)
	if err != nil || history.Health != "deleted" || history.Enabled || history.NextAt != nil || history.Version != src.Version+1 {
		t.Fatal(history, err)
	}
	for _, attention := range []bool{false, true} {
		if list, err := s.List(ctx, 1, 0, SourceFilter{Attention: attention}); err != nil || len(list.Items) != 0 {
			t.Fatal(list, err)
		}
	}
	if _, err := s.Update(ctx, src.ID, "", input, history.Version, "admin", "update"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.Submit(ctx, src.ID, "test", history.Version, "admin", "test", "test-deleted"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if opts, err := s.Options(ctx); err != nil || len(opts) != 1 || opts[0].Ref != config.Ref {
		t.Fatal(opts, err)
	}
	readded, err := s.Create(ctx, config.Ref, input, "admin", "readd", "create-after-delete")
	if err != nil || readded.ID == src.ID || readded.NextOffset != 0 {
		t.Fatal(readded, err)
	}
	attempt, err := s.Attempt(ctx, src.ID, j.Attempt.ID, false)
	if err != nil || attempt.BatchID == nil {
		t.Fatal(attempt, err)
	}
	if _, err := s.datasets.RawLine(ctx, *attempt.BatchID, 1); err != nil {
		t.Fatal(err)
	}
}

func TestFailedWritebackReleasesWorkerAndRecovers(t *testing.T) {
	dir := t.TempDir()
	s, _, cfg := setupSFTPCollection(t, dir, filepath.Join(dir, "ssh.log"), filepath.Join(dir, "generation"))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	src, err := s.Create(ctx, cfg.Ref, Input{Name: "lab", Format: "ssh_rfc3339", Interval: 30, Enabled: true}, "admin", "create", "create-failure")
	if err != nil {
		t.Fatal(err)
	}
	j, err := s.claim(ctx)
	if err != nil || j.Attempt.ID == "" {
		t.Fatal(err, j)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_failure BEFORE UPDATE ON collection_attempts WHEN NEW.status='failed' BEGIN SELECT RAISE(ABORT,'拒绝写回'); END`); err != nil {
		t.Fatal(err)
	}
	j.Source.Version++
	var log bytes.Buffer
	s.execute(ctx, j, slog.New(slog.NewTextHandler(&log, nil)))
	if ctx.Err() != nil || !strings.Contains(log.String(), "tries=3") || !strings.Contains(log.String(), "重启恢复") {
		t.Fatal(log.String())
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_failure"); err != nil {
		t.Fatal(err)
	}
	if err := s.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.Attempt(ctx, src.ID, j.Attempt.ID, false)
	if err != nil || got.Error == nil || got.Error.Code != "SOURCE_INTERRUPTED" || got.Consumed != 0 {
		t.Fatal(got, err)
	}
}

func TestScheduledSFTPCollectionAndRecovery(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	logfile := filepath.Join(dir, "ssh.log")
	generation := filepath.Join(dir, "generation")
	service, analyses, config := setupSFTPCollection(t, dir, logfile, generation)
	datasets := service.datasets
	now := time.Now().UTC()
	service.now = func() time.Time { return now }
	input := Input{Name: "server-node-01", Format: "ssh_rfc3339", Interval: 30, Enabled: false}
	source, err := service.Create(ctx, config.Ref, input, "admin", "create", "create-test-1")
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := service.Create(ctx, config.Ref, input, "admin", "replay", "create-test-1")
	if err != nil || replayed.ID != source.ID {
		t.Fatalf("创建幂等失败: %+v %v", replayed, err)
	}
	if _, err := service.Create(ctx, config.Ref, input, "admin", "second", "create-test-2"); !errors.Is(err, ErrBound) {
		t.Fatal(err)
	}
	if _, err := service.Submit(ctx, source.ID, "retry", source.Version, "admin", "disabled", "retry-test-1"); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, logfile, raw)
	preview, err := service.Submit(ctx, source.ID, "test", source.Version, "admin", "test", "preview-test-1")
	if err != nil {
		t.Fatal(err)
	}
	retryPreview, err := service.Submit(ctx, source.ID, "test", source.Version, "admin", "retry", "preview-test-1")
	if err != nil || retryPreview.ID != preview.ID {
		t.Fatal(retryPreview, err)
	}
	if _, err := service.Submit(ctx, source.ID, "test", source.Version, "admin", "conflict", "preview-test-2"); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	run := func(wanted string) Attempt {
		t.Helper()
		j, err := service.claim(ctx)
		if err != nil || j.Attempt.Kind != wanted {
			t.Fatalf("领取 %s: %+v %v", wanted, j.Attempt, err)
		}
		service.execute(ctx, j, logger)
		a, err := service.Attempt(ctx, source.ID, j.Attempt.ID, true)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := run("test"); a.Status != "succeeded" || len(a.Preview) != 5 || a.Consumed != 0 || a.ID != preview.ID {
		t.Fatalf("预览异常: %+v", a)
	}
	readonly, err := service.Attempt(ctx, source.ID, preview.ID, false)
	if err != nil || readonly.Preview != nil {
		t.Fatal("预览泄露给只读角色", err)
	}
	current, err := service.Get(ctx, source.ID)
	if err != nil || current.LastSuccess != nil || current.NextOffset != 0 {
		t.Fatal(current, err)
	}

	input.Enabled = true
	source, err = service.Update(ctx, source.ID, "", input, source.Version, "admin", "enable")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Update(ctx, source.ID, "", input, 1, "admin", "stale"); !errors.Is(err, ErrVersion) {
		t.Fatal(err)
	}
	// 启用采集后再发布，下一次调度应冻结此时的最新版本。
	spec, err := os.ReadFile("../../../engine/testdata/rules/R-001.json")
	if err != nil {
		t.Fatal(err)
	}
	draft, err := analyses.SaveDraft(ctx, "R-001", 0, spec, "admin", "save-rule")
	if err != nil {
		t.Fatal(err)
	}
	published, err := analyses.Publish(ctx, "R-001", draft.Revision, draft.RowVersion, "admin", "publish-rule")
	if err != nil || published.Snapshot.Version != 2 {
		t.Fatal(published, err)
	}
	first := run("scheduled")
	if first.Status != "succeeded" || first.Valid != 5 || first.BatchID == nil {
		t.Fatalf("首次调度失败: %+v code=%+v", first, first.Error)
	}

	runContext, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); analyses.Run(runContext, logger) }()
	defer func() { cancel(); <-done }()
	limit := time.Now().Add(4 * time.Second)
	for {
		alerts, err := analyses.Alerts(ctx, analysis.Filter{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if len(alerts.Items) == 1 {
			if alerts.Items[0].Finding.RuleVersion != 2 {
				t.Fatal("实际采集批次未使用调度时的发布版", alerts.Items[0])
			}
			evidence, err := analyses.Evidence(ctx, alerts.Items[0].ID, analysis.Filter{Limit: 10})
			if err != nil || len(evidence.Items) != 5 {
				t.Fatal(evidence, err)
			}
			for i := range evidence.Items {
				line, err := datasets.RawLine(ctx, *first.BatchID, int64(i+1))
				if err != nil || !bytes.Contains([]byte(line.Text), []byte("Failed password")) {
					t.Fatal(line, err)
				}
			}
			break
		}
		if time.Now().After(limit) {
			t.Fatal("自动任务未发布站内告警")
		}
		time.Sleep(10 * time.Millisecond)
	}

	now = now.Add(30 * time.Second)
	empty := run("scheduled")
	if empty.Status != "succeeded" || empty.BatchID != nil || empty.Consumed != 0 {
		t.Fatal(empty)
	}

	// 未换行保留断点，之后一次消费完整行并定位绝对位置。
	extra := []byte("2026-11-26T11:00:00+08:00 server-node-01 sshd[22001]: Failed password for user from 192.0.2.11 port 49101 ssh2")
	writeTestFile(t, logfile, append(append([]byte(nil), raw...), extra...))
	now = now.Add(30 * time.Second)
	if a := run("scheduled"); a.Consumed != 0 || a.BatchID != nil || a.Status != "succeeded" {
		t.Fatal(a)
	}
	full := append(append(append([]byte(nil), raw...), extra...), '\n')
	writeTestFile(t, logfile, full)

	// 在自动任务意图写入时失败，数据集、原文引用和断点一起回滚。
	if _, err := service.db.Exec(`CREATE TRIGGER test_abort BEFORE INSERT ON analysis_intents BEGIN SELECT RAISE(ABORT,'synthetic rollback'); END`); err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	failed := run("scheduled")
	if failed.Status != "failed" || failed.Error.Code != "SOURCE_COMMIT_FAILED" || failed.BatchID != nil {
		t.Fatal(failed)
	}
	current, err = service.Get(ctx, source.ID)
	if err != nil || current.NextOffset != int64(len(raw)) || current.Health != "failed" {
		t.Fatal(current, err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "raw"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if _, err := service.db.Exec("DROP TRIGGER test_abort"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Submit(ctx, source.ID, "retry", source.Version, "admin", "recover", "retry-test-2"); err != nil {
		t.Fatal(err)
	}
	resumed := run("retry")
	if resumed.Status != "succeeded" || resumed.Valid != 1 || resumed.BatchID == nil {
		t.Fatal(resumed)
	}
	line, err := datasets.RawLine(ctx, *resumed.BatchID, 6)
	if err != nil || line.ByteOffset != int64(len(raw)) || line.Text != string(extra)+"\n" {
		t.Fatal(line, err)
	}

	// 晚到事件必须在同一发布事务内失败，来源断点与已发布批次均保持原状。
	lateLine := []byte("2026-11-26T10:30:00+08:00 server-node-01 sshd[22002]: Failed password for user from 192.0.2.11 port 49102 ssh2\n")
	writeTestFile(t, logfile, append(append([]byte(nil), full...), lateLine...))
	now = now.Add(30 * time.Second)
	late := run("scheduled")
	if late.Status != "failed" || late.Error == nil || late.Error.Code != "SOURCE_EVENT_TIME_REGRESSED" || late.BatchID != nil {
		t.Fatal(late)
	}
	current, err = service.Get(ctx, source.ID)
	if err != nil || current.NextOffset != int64(len(full)) || current.Health != "failed" {
		t.Fatal(current, err)
	}
	var batches int
	if err := service.db.QueryRow(`SELECT count(*) FROM collection_batches`).Scan(&batches); err != nil || batches != 2 {
		t.Fatal(batches, err)
	}

	// 全异常按诊断批次前进，无额外分析意图。
	withInvalid := append(append([]byte(nil), full...), []byte("invalid line\n")...)
	writeTestFile(t, logfile, withInvalid)
	now = now.Add(30 * time.Second)
	invalid := run("scheduled")
	if invalid.Status != "succeeded" || invalid.Invalid != 1 || invalid.BatchID == nil {
		t.Fatal(invalid)
	}
	var intents int
	if err := service.db.QueryRow("SELECT count(*) FROM analysis_intents").Scan(&intents); err != nil || intents != 2 {
		t.Fatal(intents, err)
	}

	writeTestFile(t, generation, []byte("synthetic-2\n"))
	now = now.Add(30 * time.Second)
	if a := run("scheduled"); a.Error == nil || a.Error.Code != "SOURCE_GENERATION_CHANGED" {
		t.Fatal(a)
	}
	writeTestFile(t, generation, []byte("synthetic-1\n"))
	writeTestFile(t, logfile, raw)
	now = now.Add(30 * time.Second)
	if a := run("scheduled"); a.Error == nil || a.Error.Code != "SOURCE_CURSOR_MISMATCH" {
		t.Fatal(a)
	}
	writeTestFile(t, logfile, withInvalid)

	now = now.Add(30 * time.Second)
	j, err := service.claim(ctx)
	if err != nil || j.Attempt.ID == "" {
		t.Fatal(j, err)
	}
	if err := service.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	recovered, err := service.Attempt(ctx, source.ID, j.Attempt.ID, false)
	if err != nil || recovered.Error == nil || recovered.Error.Code != "SOURCE_INTERRUPTED" {
		t.Fatal(recovered, err)
	}
	if _, err := service.Submit(ctx, source.ID, "retry", source.Version, "admin", "stale", "retry-test-3"); err != nil {
		t.Fatal(err)
	}
	stale, err := service.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	input.Enabled = false
	if _, err := service.Update(ctx, source.ID, "", input, source.Version, "admin", "disable"); err != nil {
		t.Fatal(err)
	}
	service.execute(ctx, stale, logger)
	if a, err := service.Attempt(ctx, source.ID, stale.Attempt.ID, false); err != nil || a.Error == nil || a.Error.Code != "SOURCE_CONFIG_CHANGED" {
		t.Fatal(a, err)
	}
	current, err = service.Get(ctx, source.ID)
	if err != nil || current.Health != "disabled" || current.NextAt != nil || current.NextOffset != int64(len(withInvalid)) {
		t.Fatal(current, err)
	}
}

func TestSFTPRejectsHostIdentityAndLongLine(t *testing.T) {
	dir := t.TempDir()
	logfile := filepath.Join(dir, "ssh.log")
	gen := filepath.Join(dir, "generation")
	writeTestFile(t, logfile, nil)
	writeTestFile(t, gen, []byte("synthetic-1\n"))
	config := syntheticSFTP(t, dir, logfile, gen)
	entries, err := loadEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	item := entries[config.Ref]
	wrong := item
	wrong.hostKey = testSigner(t).PublicKey()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := dialRemote(ctx, wrong); !errors.Is(err, problem("SOURCE_HOST_KEY_MISMATCH")) {
		t.Fatal(err)
	}
	wrong = item
	wrong.signer = testSigner(t)
	if _, err := dialRemote(ctx, wrong); !errors.Is(err, problem("SOURCE_AUTH_FAILED")) {
		t.Fatal(err)
	}
	if _, err := completeBytes(bytes.Repeat([]byte{'x'}, maxLine), 100); !errors.Is(err, problem("SOURCE_LINE_TOO_LONG")) {
		t.Fatal(err)
	}
	loopback := unreachableAddress(t)
	wrong.Address = loopback
	if _, err := dialRemote(ctx, wrong); !errors.Is(err, problem("SOURCE_UNREACHABLE")) {
		t.Fatal(err)
	}
}

func writeTestFile(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func unreachableAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	listener.Close()
	return address
}

func testSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, p, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(p)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func syntheticSFTP(t *testing.T, dir, logfile, generation string) entry {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	client, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	host := testSigner(t)
	config := &ssh.ServerConfig{PublicKeyCallback: func(meta ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		if meta.User() != "fixture" || !bytes.Equal(key.Marshal(), client.PublicKey().Marshal()) {
			return nil, errors.New("非合成客户端")
		}
		return nil, nil
	}}
	config.AddHostKey(host)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			workers.Go(func() {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				transport, channels, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				defer transport.Close()
				go ssh.DiscardRequests(requests)
				for channel := range channels {
					if channel.ChannelType() != "session" {
						channel.Reject(ssh.UnknownChannelType, "仅 SFTP")
						continue
					}
					stream, requests, err := channel.Accept()
					if err != nil {
						return
					}
					defer stream.Close()
					for request := range requests {
						var value struct{ Name string }
						ok := request.Type == "subsystem" && ssh.Unmarshal(request.Payload, &value) == nil && value.Name == "sftp"
						_ = request.Reply(ok, nil)
						if !ok {
							continue
						}
						server, err := sftp.NewServer(stream, sftp.ReadOnly())
						if err != nil {
							return
						}
						defer server.Close()
						_ = server.Serve()
						return
					}
				}
			})
		}
	}()
	t.Cleanup(func() { listener.Close(); <-done; workers.Wait() })
	pemBlock, err := ssh.MarshalPrivateKey(private, "合成测试")
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "private"), pem.EncodeToMemory(pemBlock))
	writeTestFile(t, filepath.Join(dir, "host.pub"), ssh.MarshalAuthorizedKey(host.PublicKey()))
	remotePath := func(name string) string {
		// macOS 的临时目录祖先可能是符号链接；只规范化夹具父目录，
		// 保留文件本身的类型，使运行时仍能拒绝符号链接文件。
		parent, err := filepath.EvalSymlinks(filepath.Dir(name))
		if err != nil {
			t.Fatal(err)
		}
		s := filepath.ToSlash(filepath.Join(parent, filepath.Base(name)))
		if !strings.HasPrefix(s, "/") {
			s = "/" + s
		}
		return s
	}
	e := entry{Ref: "test-source", Label: "合成日志", Connection: Connection{Address: listener.Addr().String(), User: "fixture", LogPath: remotePath(logfile), GenerationPath: remotePath(generation), HostKeyFile: "host.pub", PrivateKeyFile: "private"}}
	raw, err := json.Marshal([]entry{e})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "sources.json"), raw)
	return e
}

func TestSyntheticSFTPRejectsLinkedLogFile(t *testing.T) {
	dir := t.TempDir()
	logfile, marker := filepath.Join(dir, "ssh.log"), filepath.Join(dir, "generation")
	writeTestFile(t, marker, []byte("synthetic-1\n"))
	writeTestFile(t, filepath.Join(dir, "actual.log"), []byte("合成日志\n"))
	if err := os.Symlink(filepath.Join(dir, "actual.log"), logfile); err != nil {
		t.Skipf("本机不允许创建符号链接：%v", err)
	}
	config := syntheticSFTP(t, dir, logfile, marker)
	entries, err := loadEntries(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reader, err := dialRemote(ctx, entries[config.Ref])
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	if _, err := reader.OpenRegular(config.LogPath); !errors.Is(err, problem("SOURCE_PATH_DENIED")) {
		t.Fatalf("符号链接日志仍须拒绝：%v", err)
	}
}

func TestPendingHostBinding(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s, _, config := setupSFTPCollection(t, dir, filepath.Join(dir, "ssh.log"), filepath.Join(dir, "generation"))
	input := Input{Name: "lab", Format: "ssh_rfc3339", Interval: 60}
	host, err := s.Create(ctx, "", input, "admin", "register", "register-host-01")
	if err != nil || host.Health != "pending" || host.NextAt != nil {
		t.Fatal(host, err)
	}
	replay, err := s.Create(ctx, "", input, "admin", "register", "register-host-01")
	if err != nil || replay.ID != host.ID {
		t.Fatal(replay, err)
	}
	for _, kind := range []string{"test", "retry"} {
		if _, err := s.Submit(ctx, host.ID, kind, 1, "admin", "attempt", "pending-host-01"); !errors.Is(err, ErrPending) {
			t.Fatal(err)
		}
	}
	input.Enabled = true
	for _, ref := range []string{"", "unknown"} {
		if _, err := s.Update(ctx, host.ID, ref, input, 1, "admin", "enable"); err == nil {
			t.Fatal("未授权主机被启用")
		}
	}
	input.Enabled = false
	other, err := s.Create(ctx, "", input, "admin", "other", "register-host-02")
	if err != nil {
		t.Fatal(err)
	}
	bound, err := s.Update(ctx, host.ID, config.Ref, input, 1, "admin", "bind")
	if err != nil || bound.Health != "disabled" || bound.Version != 2 || bound.binding != s.entries[config.Ref].binding {
		t.Fatal(bound, err)
	}
	if options, err := s.Options(ctx); err != nil || len(options) != 0 {
		t.Fatal(options, err)
	}
	if _, err := s.Update(ctx, other.ID, config.Ref, input, 1, "admin", "duplicate"); !errors.Is(err, ErrBound) {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, host.ID, config.Ref, input, 1, "admin", "stale"); !errors.Is(err, ErrVersion) {
		t.Fatal(err)
	}
	if _, err := s.Update(ctx, host.ID, config.Ref, input, 2, "admin", "rebind"); err == nil {
		t.Fatal("重复绑定")
	}
	if _, err := s.Submit(ctx, host.ID, "test", 2, "admin", "preview", "bound-host-01"); err != nil {
		t.Fatal(err)
	}
}
