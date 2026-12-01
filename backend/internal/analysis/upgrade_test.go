package analysis

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/backend/migrations"
)

func TestUpgradeDatasetDatabasePreservesSnapshots(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := repository.Open(ctx, filepath.Join(dir, "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.DB.Exec(`CREATE TABLE schema_migrations(name TEXT PRIMARY KEY, checksum TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0001_identity.sql", "0002_datasets.sql"} {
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
