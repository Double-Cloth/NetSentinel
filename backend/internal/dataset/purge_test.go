package dataset

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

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
