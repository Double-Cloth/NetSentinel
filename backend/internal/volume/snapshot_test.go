package volume

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestConcurrentBackupPublishesOnePair(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "netsentinel.db"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "same.tar.gz")
	start := make(chan struct{})
	results := make(chan error, 4)
	for range cap(results) {
		go func() { <-start; results <- Backup(source, archive) }()
	}
	close(start)
	success := 0
	for range cap(results) {
		if <-results == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("同名备份成功 %d 次", success)
	}
	if err := Restore(archive, t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

func TestBackupDirectoryAlias(t *testing.T) {
	source := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(source, alias); err != nil {
		t.Skipf("环境不支持目录符号链接: %v", err)
	}
	if _, _, err := checkedPaths(source, filepath.Join(alias, "snapshot.tar.gz")); err == nil {
		t.Fatal("归档不能通过目录别名写入源卷")
	}
}

func TestBackupRestore(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	target := filepath.Join(root, "target")
	for _, dir := range []string{source, target, filepath.Join(source, "raw")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(source, "netsentinel.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE sample (value TEXT); INSERT INTO sample VALUES ('synthetic alert')"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{"raw/sample.log": "synthetic log\n"}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(source, filepath.FromSlash(name)), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	archive := filepath.Join(root, "snapshot.tar.gz")
	if err := Backup(source, archive); err != nil {
		t.Fatal(err)
	}
	if err := Backup(source, archive); err == nil || !strings.Contains(err.Error(), "已存在") {
		t.Fatalf("重复备份应拒绝覆盖: %v", err)
	}
	if err := Restore(archive, target); err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Fatalf("恢复文件 %s: %q, %v", name, got, err)
		}
	}
	restoredDB, err := sql.Open("sqlite", filepath.Join(target, "netsentinel.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	var value string
	if err := restoredDB.QueryRow("SELECT value FROM sample").Scan(&value); err != nil || value != "synthetic alert" {
		t.Fatalf("恢复数据库行: %q, %v", value, err)
	}
	if err := Restore(archive, target); err == nil || !strings.Contains(err.Error(), "必须为空") {
		t.Fatalf("非空目标应拒绝恢复: %v", err)
	}
	if err := os.WriteFile(archive, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(root, "empty")
	if err := os.Mkdir(empty, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Restore(archive, empty); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("损坏备份应拒绝恢复: %v", err)
	}
	items, err := os.ReadDir(empty)
	if err != nil || len(items) != 0 {
		t.Fatalf("校验失败后目标应仍为空: %v, %v", items, err)
	}
}

func TestRestoreRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	archive := filepath.Join(root, "malicious.tar.gz")
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	tw := tar.NewWriter(gz)
	for _, name := range []string{"netsentinel.db", "../escaped"} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: 1, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, buffer.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(buffer.Bytes())
	if err := os.WriteFile(archive+".sha256", []byte(hex.EncodeToString(digest[:])+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Restore(archive, target); err == nil || !strings.Contains(err.Error(), "非法路径") {
		t.Fatalf("越界路径应被拒绝: %v", err)
	}
	items, err := os.ReadDir(target)
	if err != nil || len(items) != 0 {
		t.Fatalf("非法归档不应写入目标: %v, %v", items, err)
	}
}

func TestRestorePreflight(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []string
		corrupt bool
	}{
		{"文件先出现", []string{"raw", "raw/line"}, false},
		{"子项先出现", []string{"raw/line", "raw"}, false},
		{"压缩流校验尾损坏", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			gz := gzip.NewWriter(&buf)
			tw := tar.NewWriter(gz)
			for _, name := range append([]string{"netsentinel.db"}, tc.entries...) {
				if err := tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0600}); err != nil {
					t.Fatal(err)
				}
			}
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
			raw := buf.Bytes()
			if tc.corrupt {
				raw[len(raw)-8] ^= 1
			}
			file := filepath.Join(t.TempDir(), "sample.tar.gz")
			if err := os.WriteFile(file, raw, 0600); err != nil {
				t.Fatal(err)
			}
			digest := sha256.Sum256(raw)
			if err := os.WriteFile(file+".sha256", []byte(hex.EncodeToString(digest[:])), 0600); err != nil {
				t.Fatal(err)
			}
			target := t.TempDir()
			if err := Restore(file, target); err == nil {
				t.Fatal("应拒绝无效归档")
			}
			if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
				t.Fatalf("预检失败后目标卷应为空 %v %v", entries, err)
			}
		})
	}
}
