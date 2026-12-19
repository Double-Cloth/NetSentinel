package dataset

import (
	"bytes"
	"context"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

const sshLine = "2026-11-13T12:00:00Z lab sshd[1]: Failed password for root from 192.0.2.10 port 2222 ssh2"

func setup(t testing.TB) (*Service, *repository.Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := repository.Open(context.Background(), filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('admin','admin','unused','admin',0)`); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(store.DB, dir)
	if err != nil {
		t.Fatal(err)
	}
	return s, store
}

func BenchmarkImport1000(b *testing.B) {
	s, _ := setup(b)
	for i := 0; b.Loop(); i++ {
		host := "lab-" + strconv.Itoa(i)
		raw := bytes.Repeat(bytes.Replace([]byte(sshLine+"\n"), []byte("lab"), []byte(host), 1), 1000)
		result, err := s.Import(b.Context(), Input{Format: "ssh_rfc3339", SourceHost: host}, raw, "admin", "bench")
		if err != nil || result.Reused || result.Dataset.ValidLines != 1000 {
			b.Fatal(result, err)
		}
	}
}

func BenchmarkReimport1000(b *testing.B) {
	s, _ := setup(b)
	input := Input{Format: "ssh_rfc3339", SourceHost: "lab"}
	raw := bytes.Repeat([]byte(sshLine+"\n"), 1000)
	first, err := s.Import(b.Context(), input, raw, "admin", "first")
	if err != nil || first.Reused || first.Dataset.ValidLines != 1000 {
		b.Fatal(first, err)
	}
	b.SetBytes(int64(len(raw)))
	for b.Loop() {
		result, err := s.Import(b.Context(), input, raw, "admin", "repeat")
		if err != nil || !result.Reused || result.Dataset != first.Dataset {
			b.Fatal(result, err)
		}
	}
}

// 只测启动核对，使用独立临时库和已被引用的空原文，排除文件创建与删除成本。
func BenchmarkRecoverRaw1000(b *testing.B) {
	s, store := setup(b)
	tx, err := store.DB.Begin()
	if err != nil {
		b.Fatal(err)
	}
	defer tx.Rollback()
	encoding := base32.StdEncoding.WithPadding(base32.NoPadding)
	for i := range 1000 {
		var key [16]byte
		binary.BigEndian.PutUint64(key[:8], uint64(i))
		id := encoding.EncodeToString(key[:])
		if _, err := tx.Exec(`INSERT INTO datasets VALUES (?,?,'ssh_rfc3339','lab','1.0.0',0,'','failed',0,0,0,0,0)`, id, hash(key[:])); err != nil {
			b.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO source_files VALUES (?,?,?,?,0)`, id, id, id+".raw", hash(nil)); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.directory, id+".raw"), nil, 0600); err != nil {
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if err := s.RecoverRaw(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
	if files, err := os.ReadDir(s.directory); err != nil || len(files) != 1000 {
		b.Fatal("恢复检查误删了已发布原文", len(files), err)
	}
}

func TestReimportReturnsCurrentLabelAndVersion(t *testing.T) {
	s, store := setup(t)
	ctx := t.Context()
	input := Input{Format: "ssh_rfc3339", SourceHost: "lab"}
	raw := []byte(sshLine)
	first, err := s.Import(ctx, input, raw, "admin", "initial")
	if err != nil {
		t.Fatal(err)
	}
	id := first.Dataset.ID
	if err := s.Rename(ctx, id, "交接记录", 0, "admin", "rename"); err != nil {
		t.Fatal(err)
	}
	want, err := s.Get(ctx, id)
	if err != nil || want.DisplayName != "交接记录" || want.RowVersion != 1 {
		t.Fatal(want, err)
	}
	got, err := s.Import(ctx, input, raw, "admin", "retry")
	if err != nil || !got.Reused || got.Dataset != want {
		t.Fatalf("重复补录返回的名称或版本与详情不符：%+v %v", got, err)
	}
	if _, err := store.DB.Exec("UPDATE users SET enabled=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, input, raw, "admin", "revoked"); !errors.Is(err, ErrPermission) {
		t.Fatal("重复补录未复核管理员权限", err)
	}
}

func TestRecoverRawKeepsPublishedAndUnmanagedFiles(t *testing.T) {
	s, _ := setup(t)
	ctx := t.Context()
	first, err := s.Import(ctx, Input{Format: "ssh_rfc3339", SourceHost: "lab"}, []byte(sshLine), "admin", "first")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, first.Dataset.ID, "admin", "hide"); err != nil {
		t.Fatal(err)
	}
	orphan := "ABCDEFGHIJKLMNOPQRSTUVWXYZ.raw"
	for _, name := range []string{orphan, "keep.log"} {
		if err := s.writeRaw(name, []byte("合成数据")); err != nil {
			t.Fatal(err)
		}
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.RecoverRaw(stopped); !errors.Is(err, context.Canceled) {
		t.Fatal("已取消仍开始恢复", err)
	}
	if files, err := os.ReadDir(s.directory); err != nil || len(files) != 3 {
		t.Fatal(files, err)
	}
	if err := s.RecoverRaw(ctx); err != nil {
		t.Fatal(err)
	}
	if line, err := s.RawLine(ctx, first.Dataset.ID, 1); err != nil || line.Text != sshLine {
		t.Fatal("逻辑删除的历史证据丢失", line, err)
	}
	if _, err := os.Stat(filepath.Join(s.directory, orphan)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("未清理未引用的托管原文", err)
	}
	if _, err := os.Stat(filepath.Join(s.directory, "keep.log")); err != nil {
		t.Fatal(err)
	}
}

func TestInsertBatchesRollbackTogether(t *testing.T) {
	s, store := setup(t)
	ctx := t.Context()
	raw := bytes.Repeat([]byte(sshLine+"\n"), insertBatchSize+1)
	input := Input{Format: "ssh_rfc3339", SourceHost: "lab"}
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_tail BEFORE INSERT ON events WHEN NEW.event_index>` + strconv.Itoa(insertBatchSize) + ` BEGIN SELECT RAISE(ABORT,'拒绝末块'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, input, raw, "admin", "reject"); err == nil {
		t.Fatal("未触发末块故障")
	}
	for _, table := range []string{"datasets", "source_files", "raw_lines", "events", "audit_logs"} {
		var n int
		if err := store.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatal(table, n, err)
		}
	}
	if entries, err := os.ReadDir(s.directory); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if _, err := store.DB.Exec("DROP TRIGGER reject_tail"); err != nil {
		t.Fatal(err)
	}
	result, err := s.Import(ctx, input, raw, "admin", "retry")
	if err != nil || result.Reused {
		t.Fatal(result, err)
	}
	page, err := s.Events(ctx, result.Dataset.ID, Filter{Limit: 2, Offset: insertBatchSize - 1})
	if err != nil || len(page.Items) != 2 || page.HasMore {
		t.Fatal(page, err)
	}
	for i, e := range page.Items {
		if e.Index != int64(insertBatchSize+i) || e.RawRef.LineNo != e.Index {
			t.Fatal(e)
		}
	}
}

func TestPublishReplayOrderingAndEvidence(t *testing.T) {
	s, store := setup(t)
	ctx := context.Background()
	input := Input{Format: "ssh_rfc3339", SourceHost: "lab"}
	raw := []byte("2026-11-13T12:00:02Z lab sshd[1]: Accepted publickey for root from 192.0.2.10 port 2222 ssh2\r\n" + sshLine + "\n\nmalformed")
	result, err := s.Import(ctx, input, raw, "admin", "request")
	if err != nil {
		t.Fatal(err)
	}
	d := result.Dataset
	if result.Reused || d.Status != "ready" || d.TotalLines != 4 || d.ValidLines != 2 || d.IgnoredLines != 1 || d.ErrorLines != 1 {
		t.Fatalf("统计错误：%+v", result)
	}
	events, err := s.Events(ctx, d.ID, Filter{Limit: 1})
	if err != nil || len(events.Items) != 1 || !events.HasMore || events.Items[0].Index != 1 || events.Items[0].RawRef.LineNo != 2 {
		t.Fatalf("排序分页错误：%+v %v", events, err)
	}
	for _, filter := range []Filter{{Limit: 50, IP: "192.0.2.10", Username: "root"}, {Limit: 50, Source: "ssh"}} {
		page, err := s.Events(ctx, d.ID, filter)
		if err != nil || len(page.Items) != 2 {
			t.Fatalf("筛选错误：%+v %v", page, err)
		}
	}
	page, err := s.Events(ctx, d.ID, Filter{Limit: 50, IP: "192.0.2.99"})
	if err != nil || len(page.Items) != 0 {
		t.Fatal("IP 筛选未生效", err)
	}
	line, err := s.RawLine(ctx, d.ID, 2)
	if err != nil || line.Text != sshLine+"\n" || line.RawHash != events.Items[0].RawRef.RawHash {
		t.Fatalf("原文错误：%+v %v", line, err)
	}
	lines, err := s.Lines(ctx, d.ID, Filter{Limit: 50, Classification: "error"})
	if err != nil || len(lines.Items) != 1 || lines.Items[0].LineNo != 4 {
		t.Fatalf("诊断错误：%+v %v", lines, err)
	}
	repeat, err := s.Import(ctx, input, raw, "admin", "repeat")
	if err != nil || !repeat.Reused || repeat.Dataset != d {
		t.Fatalf("复用错误：%+v %v", repeat, err)
	}
	var audits int
	if err := store.DB.QueryRow(`SELECT count(*) FROM audit_logs`).Scan(&audits); err != nil || audits != 2 {
		t.Fatal("审计错误", audits, err)
	}
	for _, table := range []string{"datasets", "source_files", "events", "raw_lines"} {
		if _, err := store.DB.Exec("DELETE FROM " + table); err == nil {
			t.Fatalf("%s 应不可删除", table)
		}
	}
	if _, err := store.DB.Exec(`UPDATE datasets SET source_host = 'changed'`); err == nil {
		t.Fatal("ready 数据集不可修改")
	}
	if _, err := s.RawLine(ctx, d.ID, 99); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestDiagnosticsAndInvalidConfiguration(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	for _, raw := range []string{"", "\n", "invalid\n"} {
		result, err := s.Import(ctx, Input{Format: "ssh_rfc3339", SourceHost: "lab"}, []byte(raw), "admin", "diagnostic")
		if err != nil || result.Dataset.Status != "failed" || result.Dataset.ValidLines != 0 {
			t.Fatalf("零事件不能 ready：%+v %v", result, err)
		}
	}
	for _, input := range []Input{
		{Format: "ssh_rfc3164", SourceHost: "lab"},
		{Format: "ssh_rfc3339", SourceHost: "lab", Year: 2026},
		{Format: "unknown", SourceHost: "lab"},
	} {
		if _, err := s.Import(ctx, input, []byte(sshLine), "admin", "invalid"); err == nil {
			t.Fatal("配置应拒绝", input)
		}
	}
	if _, err := s.List(ctx, Filter{Limit: 101}); !errors.Is(err, ErrFilter) {
		t.Fatal(err)
	}
	if _, err := s.Events(ctx, "missing", Filter{Limit: 50}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestAuditFailureRollsBackAndRemovesRaw(t *testing.T) {
	s, store := setup(t)
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_import BEFORE INSERT ON audit_logs BEGIN SELECT RAISE(ABORT, 'test fault'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(context.Background(), Input{Format: "ssh_rfc3339", SourceHost: "lab"}, []byte(sshLine), "admin", "fault"); err == nil {
		t.Fatal("注入失败未生效")
	}
	for _, table := range []string{"datasets", "source_files", "events", "raw_lines", "audit_logs"} {
		var n int
		if err := store.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Fatal(table, n, err)
		}
	}
	files, err := os.ReadDir(s.directory)
	if err != nil || len(files) != 0 {
		t.Fatal("失败原文未清理", files, err)
	}
}

func TestSkippedAuditRollsBackDatasetChanges(t *testing.T) {
	s, store := setup(t)
	ctx := t.Context()
	created, err := s.Import(ctx, Input{Format: "ssh_rfc3339", SourceHost: "lab"}, []byte(sshLine), "admin", "first")
	if err != nil {
		t.Fatal(err)
	}
	id := created.Dataset.ID
	if _, err := store.DB.Exec("CREATE TRIGGER skip_audit BEFORE INSERT ON audit_logs BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.Rename(ctx, id, "不会保存", 0, "admin", "rename"); err == nil {
		t.Fatal("缺少审计仍修改了名称")
	}
	if err := s.Delete(ctx, id, "admin", "delete"); err == nil {
		t.Fatal("缺少审计仍删除了数据集")
	}
	if _, err := store.DB.Exec("DROP TRIGGER skip_audit; CREATE TRIGGER skip_delete BEFORE INSERT ON dataset_deletions BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, id, "admin", "skip"); err == nil {
		t.Fatal("未写入删除标记仍返回成功")
	}
	got, err := s.Get(ctx, id)
	if err != nil || got != created.Dataset {
		t.Fatal("失败操作应保留原数据集", got, err)
	}
}

func TestPublicationRechecksAdministrator(t *testing.T) {
	s, store := setup(t)
	if _, err := store.DB.Exec(`UPDATE users SET role = 'analyst' WHERE id = 'admin'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(context.Background(), Input{Format: "ssh_rfc3339", SourceHost: "lab"}, []byte(sshLine), "admin", "revoked"); !errors.Is(err, ErrPermission) {
		t.Fatal("发布事务必须重新检查权限", err)
	}
	var count int
	if err := store.DB.QueryRow(`SELECT count(*) FROM datasets`).Scan(&count); err != nil || count != 0 {
		t.Fatal("权限失败发布了数据", count, err)
	}
}

func TestConcurrentReplayAndIntegrity(t *testing.T) {
	s, store := setup(t)
	ctx := context.Background()
	input := Input{Format: "ssh_rfc3339", SourceHost: "lab"}
	var wg sync.WaitGroup
	results := make(chan ImportResult, 2)
	for range 2 {
		wg.Go(func() {
			r, err := s.Import(ctx, input, []byte(sshLine), "admin", "parallel")
			if err != nil {
				t.Error(err)
				return
			}
			results <- r
		})
	}
	wg.Wait()
	close(results)
	var id string
	created := 0
	for r := range results {
		if id != "" && id != r.Dataset.ID {
			t.Fatal("重复数据集")
		}
		id = r.Dataset.ID
		if !r.Reused {
			created++
		}
	}
	if created != 1 {
		t.Fatal("并发发布次数错误", created)
	}
	var name string
	if err := store.DB.QueryRow(`SELECT storage_name FROM source_files`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.directory, name)
	if err := os.WriteFile(path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RawLine(ctx, id, 1); !errors.Is(err, ErrIntegrity) {
		t.Fatal("篡改未拒绝", err)
	}
	if _, err := s.Import(ctx, input, []byte(sshLine), "admin", "repeat"); !errors.Is(err, ErrIntegrity) {
		t.Fatal("损坏输入不可静默复用", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RawLine(ctx, id, 1); !errors.Is(err, ErrIntegrity) {
		t.Fatal("缺失未拒绝", err)
	}
}

func TestCancellationAndFilesystemFailure(t *testing.T) {
	s, _ := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Import(ctx, Input{Format: "ssh_rfc3339", SourceHost: "lab"}, []byte(sshLine), "admin", "cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.Remove(s.directory); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.directory, []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(context.Background(), Input{Format: "ssh_rfc3339", SourceHost: "lab"}, []byte(sshLine), "admin", "disk"); err == nil {
		t.Fatal("磁盘失败未拒绝")
	}
}

type storedIterator struct {
	service *Service
	id      string
	offset  int
}

func (i *storedIterator) Next(ctx context.Context) (event.Event, bool, error) {
	page, err := i.service.Events(ctx, i.id, Filter{Limit: 1, Offset: i.offset})
	if err != nil {
		return event.Event{}, false, err
	}
	if len(page.Items) == 0 {
		return event.Event{}, false, nil
	}
	i.offset++
	return page.Items[0], true, nil
}

type findingSink struct{ items []finding.Finding }

func (s *findingSink) Write(_ context.Context, f finding.Finding) error {
	s.items = append(s.items, f)
	return nil
}

func TestPersistedSnapshotR001Replay(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Import(ctx, Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "r001")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := os.ReadFile("../../../engine/testdata/rules/R-001.json")
	if err != nil {
		t.Fatal(err)
	}
	compiled, err := rule.Compile(rule.Snapshot{Spec: spec, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	compiled, err = rule.Compile(rule.Snapshot{Spec: compiled.JSON(), Version: 1, SpecHash: compiled.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	var previous []byte
	for range 2 {
		sink := &findingSink{}
		stats, err := engine.Run(ctx, &storedIterator{service: s, id: result.Dataset.ID}, []rule.CompiledRule{compiled}, engine.DefaultOptions(), sink)
		if err != nil || stats.Findings != 1 || len(sink.items) != 1 || len(sink.items[0].Evidence) != 5 {
			t.Fatalf("真实持久化输入检测失败：%+v %v", stats, err)
		}
		payload, err := json.Marshal(sink.items)
		if err != nil {
			t.Fatal(err)
		}
		if previous != nil && string(previous) != string(payload) {
			t.Fatal("重放结果或指纹不稳定")
		}
		previous = payload
		for _, evidence := range sink.items[0].Evidence {
			line, err := s.RawLine(ctx, result.Dataset.ID, evidence.RawRef.LineNo)
			if err != nil || line.RawHash != evidence.RawRef.RawHash || line.Text == "" {
				t.Fatal("证据无法追溯原始行", err)
			}
		}
	}
}

// 覆盖 SQLite 定位、整文件摘要验证和末尾原始行提取。构造及发布不计时。
func BenchmarkRawLine4MiB(b *testing.B) {
	s, _ := setup(b)
	line := []byte(sshLine + "\n")
	padding := append(bytes.Repeat([]byte("x"), 65535), '\n')
	raw := append(bytes.Repeat(padding, 63), line...)
	result, err := s.Import(b.Context(), Input{Format: "ssh_rfc3339", SourceHost: "lab"}, raw, "admin", "bench")
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(raw)))
	b.ReportAllocs()
	for b.Loop() {
		got, err := s.RawLine(b.Context(), result.Dataset.ID, 64)
		if err != nil || got.Text != string(line) {
			b.Fatalf("末行不一致 %v", err)
		}
	}
}

func TestRawRangeVerifiesWholeObject(t *testing.T) {
	s, _ := setup(t)
	name := "ABCDEFGHIJKLMNOPQRSTUVWXYZ.raw"
	body := bytes.Repeat([]byte("abcdefghijklmnopqrstuvwxyz"), 6000)
	digest := hash(body)
	if err := s.writeRaw(name, body); err != nil {
		t.Fatal(err)
	}
	size := int64(len(body))
	read := func(ctx context.Context, name string, offset, length int64) ([]byte, error) {
		return s.verifyRaw(ctx, name, digest, size, offset, length)
	}
	got, err := read(t.Context(), name, 65530, 15)
	if err != nil || !bytes.Equal(got, body[65530:65545]) {
		t.Fatal(got, err)
	}
	for _, pair := range [][2]int64{{-1, 1}, {0, -1}, {size, 1}, {1, 1 << 62}, {0, 65537}} {
		if _, err := read(t.Context(), name, pair[0], pair[1]); !errors.Is(err, ErrIntegrity) {
			t.Fatal(pair, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := read(ctx, name, 1, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	body[0]++
	if err := os.WriteFile(filepath.Join(s.directory, name), body, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := read(t.Context(), name, 65530, 15); !errors.Is(err, ErrIntegrity) || got != nil {
		t.Fatal(got, err)
	}
}
