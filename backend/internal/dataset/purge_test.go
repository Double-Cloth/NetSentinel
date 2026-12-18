package dataset

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestPurgeRemainingTasks(t *testing.T) {
	s, store := setup(t)
	ctx := t.Context()
	// 仅在临时库模拟历史清理不完整、输入已不存在的情况。
	if _, err := store.DB.Exec(`PRAGMA foreign_keys=OFF;
INSERT INTO analysis_tasks(id,dataset_id,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events,status,finished_at)
VALUES('old','missing','manual',1,'test','{}',hex(zeroblob(32)),1,'failed',2);
PRAGMA foreign_keys=ON;`); err != nil {
		t.Fatal(err)
	}
	scope, err := s.PreviewPurge(ctx, "admin")
	if err != nil || scope.Tasks != 1 || scope.Datasets != 0 || scope.Attempts != 0 {
		t.Fatal(scope, err)
	}
	// 模拟触发器遗漏任务，不能提交成功审计或返回假成功。
	if _, err := store.DB.Exec("CREATE TRIGGER skip_task BEFORE DELETE ON analysis_tasks BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Purge(ctx, scope.Revision, "admin", "incomplete"); err == nil || errors.Is(err, ErrPurgeChanged) {
		t.Fatal("未检出任务残留", err)
	}
	var audits int
	if err := store.DB.QueryRow("SELECT count(*) FROM audit_logs WHERE action='dataset.purge'").Scan(&audits); err != nil || audits != 0 {
		t.Fatal(audits, err)
	}
	if _, err := store.DB.Exec("DROP TRIGGER skip_task"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Purge(ctx, scope.Revision, "admin", "purge"); err != nil {
		t.Fatal(err)
	}
	empty, err := s.PreviewPurge(ctx, "admin")
	if err != nil || empty.Tasks != 0 {
		t.Fatal(empty, err)
	}
	if _, err := s.Purge(ctx, empty.Revision, "admin", "empty"); !errors.Is(err, ErrPurgeChanged) {
		t.Fatal(err)
	}
}

func TestPurgeGuardsAndRawRecovery(t *testing.T) {
	s, store := setup(t)
	ctx := t.Context()
	input := Input{Format: "ssh_rfc3339", SourceHost: "lab"}
	if _, err := s.Import(ctx, input, []byte(sshLine), "admin", "import"); err != nil {
		t.Fatal(err)
	}
	scope, err := s.PreviewPurge(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	purge := func() (PurgeResult, error) { return s.Purge(ctx, scope.Revision, "admin", "purge") }
	s.publishing.RLock()
	_, err = purge()
	s.publishing.RUnlock()
	if !errors.Is(err, ErrPurgeBusy) {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("UPDATE users SET enabled=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := purge(); !errors.Is(err, ErrPermission) {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("UPDATE users SET enabled=1"); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := store.DB.QueryRow("SELECT storage_name FROM source_files").Scan(&name); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.directory, name)
	// 将原文暂存到独立位置，用同名目录模拟无法安全移除的对象。
	if err := os.Rename(path, path+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	outcome, err := purge()
	if err != nil || !outcome.CleanupPending {
		t.Fatal(outcome, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		t.Fatal(err)
	}
	if err := s.RecoverRaw(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, err := s.Import(ctx, input, []byte(sshLine), "admin", "again"); err != nil {
		t.Fatal(err)
	}
	if _, err := purge(); !errors.Is(err, ErrPurgeChanged) {
		t.Fatal("旧确认不能清除数量相同的新数据", err)
	}
	scope, err = s.PreviewPurge(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(s.directory, "keep.log")
	if err := os.WriteFile(other, []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	if result, err := purge(); err != nil || result.CleanupPending {
		t.Fatal(result, err)
	}
	if files, err := os.ReadDir(s.directory); err != nil || len(files) != 1 || files[0].Name() != "keep.log" {
		t.Fatal(files, err)
	}
}
