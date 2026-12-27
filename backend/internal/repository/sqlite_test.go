package repository

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/migrations"
	"modernc.org/sqlite"
)

func TestExecOneChecksAffectedRows(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "rows.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "CREATE TABLE probe(id INTEGER PRIMARY KEY, revision INTEGER)"); err != nil {
		t.Fatal(err)
	}
	conflict := errors.New("修订冲突")
	if err := ExecRows(ctx, tx, 2, "INSERT INTO probe VALUES(1,1),(2,1)"); err != nil {
		t.Fatal(err)
	}
	const update = "UPDATE probe SET revision=revision+1 WHERE id=? AND revision=?"
	if err := ExecOne(ctx, tx, conflict, update, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := ExecOne(ctx, tx, conflict, update, 1, 1); err != conflict {
		t.Fatalf("旧版本应返回冲突，得到 %v", err)
	}
	if err := ExecOne(ctx, tx, conflict, "UPDATE probe SET revision=0"); err != conflict {
		t.Fatalf("多行写入应返回冲突，得到 %v", err)
	}
	if err := ExecOne(ctx, tx, conflict, "INSERT INTO probe VALUES(1,1)"); err == nil || err == conflict {
		t.Fatalf("主键冲突应保留数据库错误，得到 %v", err)
	}
	if _, err := tx.ExecContext(ctx, "CREATE TRIGGER skip_update BEFORE UPDATE ON probe BEGIN SELECT RAISE(IGNORE); END"); err != nil {
		t.Fatal(err)
	}
	if err := ExecOne(ctx, tx, conflict, update, 1, 0); err != conflict {
		t.Fatalf("触发器跳过写入应返回冲突，得到 %v", err)
	}
	if err := ExecRows(ctx, tx, 1, update, 1, 0); err == nil {
		t.Fatal("未指定业务冲突时也必须检查影响行数")
	}
}

func BenchmarkReady(b *testing.B) {
	store, err := Open(b.Context(), filepath.Join(b.TempDir(), "ready.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(b.Context()); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if err := store.Ready(b.Context()); err != nil {
			b.Fatal(err)
		}
	}
}

func TestMigrationSkippedHistoryRollsBackDDL(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	store.migrations = append(store.migrations, migration{"test.sql", "synthetic", "CREATE TABLE probe(id TEXT)"})
	if _, err := store.DB.Exec(`CREATE TRIGGER skip_history BEFORE INSERT ON schema_migrations BEGIN SELECT RAISE(IGNORE); END`); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err == nil {
		t.Fatal("缺失历史记录时不得提交结构变更")
	}
	if _, err := store.DB.Exec("DROP TRIGGER skip_history"); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil || store.Ready(ctx) != nil {
		t.Fatal("迁移回滚后应能重新执行", err)
	}
}

func TestMigrationHistoryMustBeContinuous(t *testing.T) {
	store, err := Open(t.Context(), filepath.Join(t.TempDir(), "gap.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec("DELETE FROM schema_migrations WHERE name='0002_datasets.sql'"); err != nil {
		t.Fatal(err)
	}
	for _, check := range []func(context.Context) error{store.Ready, store.Migrate} {
		if err := check(t.Context()); err == nil || !strings.Contains(err.Error(), "预期 0002_datasets.sql") {
			t.Fatalf("未在执行 SQL 前识别历史缺项: %v", err)
		}
	}
}

func TestUpgradeSourceConnectionPreservesCursor(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	all := store.migrations
	for i, m := range all {
		if m.name == "0017_source_connection.sql" {
			store.migrations = all[:i]
			break
		}
	}
	if len(store.migrations) == len(all) {
		t.Fatal("缺少连接迁移")
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO log_sources(id,source_ref,binding_hash,name,enabled,interval_seconds,format,year,timezone,row_version,file_generation,next_offset,next_line)
        VALUES('fixture','lab',?,'lab',1,60,'ssh_rfc3339',0,'',3,'g1',128,5)`, strings.Repeat("a", 64)); err != nil {
		t.Fatal(err)
	}
	store.migrations = all
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := store.DB.QueryRow(`SELECT connection_json IS NULL AND source_ref='lab' AND enabled=1 AND row_version=3 AND file_generation='g1' AND next_offset=128 AND next_line=5 FROM log_sources WHERE id='fixture'`).Scan(&ok); err != nil || !ok {
		t.Fatal("原绑定或断点发生变化", err)
	}
}

func TestUpgradeIdentityDatabasePreservesUserAndSession(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	raw, err := migrations.Files.ReadFile("0001_identity.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(string(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`CREATE TABLE schema_migrations(name TEXT PRIMARY KEY, checksum TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO schema_migrations VALUES(?,?,?)`, "0001_identity.sql", fmt.Sprintf("%x", sha256.Sum256(raw)), time.Now().UnixMicro()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('old','admin','hash','admin',0);
		INSERT INTO sessions VALUES('existing-token','old',100,0)`); err != nil {
		t.Fatal(err)
	}
	if store.Ready(ctx) == nil {
		t.Fatal("旧版本不能错误地就绪")
	}
	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var token, username string
	if err := store.DB.QueryRow(`SELECT token_hash, username FROM sessions JOIN users ON users.id = sessions.user_id`).Scan(&token, &username); err != nil || token != "existing-token" || username != "admin" {
		t.Fatal("升级丢失身份数据", err)
	}
	var enabled, pending int
	if err := store.DB.QueryRow(`SELECT enabled, registration_pending FROM users WHERE id='old'`).Scan(&enabled, &pending); err != nil || enabled != 1 || pending != 0 {
		t.Fatal("升级不应修改既有账号状态", err)
	}
	var approval, settingsVersion int
	if err := store.DB.QueryRow(`SELECT require_approval, row_version FROM registration_settings WHERE id=1`).Scan(&approval, &settingsVersion); err != nil || approval != 1 || settingsVersion != 1 {
		t.Fatal("升级后注册审核应默认开启", err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestWALWriterRollbackAndCommitVisibility(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "visibility.db")
	writer, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := writer.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	observer, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()
	// 立即报告竞争，使实验不依赖锁等待时长。
	if _, err := observer.DB.ExecContext(ctx, "PRAGMA busy_timeout=0"); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO audit_logs(id,action,object_type,object_id,request_id,change_json,result,created_at)
		VALUES (?, 'test', 'fixture', 'batch-1', 'request-1', '{}', 'success', 0)`
	assertCount := func(want int) {
		t.Helper()
		var count int
		err := observer.DB.QueryRowContext(ctx, "SELECT count(*) FROM audit_logs").Scan(&count)
		if err != nil || count != want {
			t.Fatalf("审计记录可见数 = %d，期望 %d，错误 %v", count, want, err)
		}
	}

	tx, err := writer.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, insert, "staged"); err != nil {
		t.Fatal(err)
	}
	assertCount(0)
	const sqliteBusy = 5
	var sqliteError *sqlite.Error
	if _, err := observer.DB.ExecContext(ctx, insert, "competing"); !errors.As(err, &sqliteError) || sqliteError.Code() != sqliteBusy {
		t.Fatalf("期望 SQLITE_BUSY，实际 %v", err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	assertCount(0)
	if _, err := observer.DB.ExecContext(ctx, insert, "competing"); err != nil {
		t.Fatal(err)
	}
	assertCount(1)
}

func TestMigrateAndConstraints(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	store, err := Open(ctx, filepath.Join(directory, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if store.Ready(ctx) == nil {
		t.Fatal("空库错误地就绪")
	}
	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if err := WritableDirectory(directory); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('u1','admin','hash','admin',0)`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('u2','other','hash','invalid',0)`,
		`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('u3','admin','hash','admin',0)`,
		`INSERT INTO sessions(token_hash,user_id,expires_at,created_at) VALUES('token','missing',1,0)`,
	} {
		if _, err := store.DB.Exec(statement); err == nil {
			t.Fatalf("约束未生效 %s", statement)
		}
	}
	if _, err := store.DB.Exec(`UPDATE schema_migrations SET checksum = 'changed'`); err != nil {
		t.Fatal(err)
	}
	if store.Ready(ctx) == nil || store.Migrate(ctx) == nil {
		t.Fatal("迁移摘要变化未拒绝")
	}
}

func TestBatchPublicationTransactionPrototype(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "batch-prototype.db")
	writer, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	observer, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer observer.Close()

	// 原型仅在临时库中建表，模拟断点、批次和排队意图的共同提交。
	for _, statement := range []string{
		`CREATE TABLE prototype_cursor (source_id TEXT PRIMARY KEY, offset INTEGER NOT NULL)`,
		`CREATE TABLE prototype_batch (id TEXT PRIMARY KEY, source_id TEXT NOT NULL, generation TEXT NOT NULL,
			start_offset INTEGER NOT NULL, UNIQUE (source_id, generation, start_offset))`,
		`CREATE TABLE prototype_intent (batch_id TEXT PRIMARY KEY REFERENCES prototype_batch(id))`,
		`INSERT INTO prototype_cursor VALUES ('ssh-fixture', 0)`,
	} {
		if _, err := writer.DB.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	assertVisible := func(wantOffset, wantBatches, wantIntents int) {
		t.Helper()
		var offset, batches, intents int
		err := observer.DB.QueryRowContext(ctx, `SELECT offset, (SELECT count(*) FROM prototype_batch),
			(SELECT count(*) FROM prototype_intent) FROM prototype_cursor WHERE source_id = 'ssh-fixture'`).Scan(&offset, &batches, &intents)
		if err != nil || offset != wantOffset || batches != wantBatches || intents != wantIntents {
			t.Fatalf("观察到断点/批次/意图 = %d/%d/%d，期望 %d/%d/%d，错误 %v",
				offset, batches, intents, wantOffset, wantBatches, wantIntents, err)
		}
	}
	publish := func(intentBatchID string) error {
		t.Helper()
		tx, err := writer.DB.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(ctx, `UPDATE prototype_cursor SET offset = 64 WHERE source_id = 'ssh-fixture' AND offset = 0`)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := result.RowsAffected()
		if err != nil || rows != 1 {
			t.Fatalf("处理旧断点失败，更新 %d 行，错误 %v", rows, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO prototype_batch VALUES ('batch-1', 'ssh-fixture', 'generation-1', 0)`); err != nil {
			t.Fatal(err)
		}
		assertVisible(0, 0, 0)
		if _, err := tx.ExecContext(ctx, `INSERT INTO prototype_intent VALUES (?)`, intentBatchID); err != nil {
			return err
		}
		assertVisible(0, 0, 0)
		return tx.Commit()
	}
	var sqliteError *sqlite.Error
	const sqliteConstraintForeignKey = 787
	if err := publish("missing"); !errors.As(err, &sqliteError) || sqliteError.Code() != sqliteConstraintForeignKey {
		t.Fatalf("注入失败应触发外键约束，实际 %v", err)
	}
	assertVisible(0, 0, 0)
	if err := publish("batch-1"); err != nil {
		t.Fatal(err)
	}
	assertVisible(64, 1, 1)
	result, err := writer.DB.ExecContext(ctx, `UPDATE prototype_cursor SET offset = 128 WHERE source_id = 'ssh-fixture' AND offset = 0`)
	if err != nil {
		t.Fatal(err)
	}
	if rows, err := result.RowsAffected(); err != nil || rows != 0 {
		t.Fatalf("提交后旧断点应失效，更新 %d 行，错误 %v", rows, err)
	}
	assertVisible(64, 1, 1)
}

func TestLegacyWindowsMigration(t *testing.T) {
	ctx := context.Background()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const name = "0012_dataset_deletions.sql"
	raw, err := migrations.Files.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	legacy := fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))))
	if _, err := store.DB.Exec("UPDATE schema_migrations SET checksum=? WHERE name=?", legacy, name); err != nil {
		t.Fatal(err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := store.DB.QueryRow("SELECT checksum FROM schema_migrations WHERE name=?", name).Scan(&stored); err != nil || stored != legacy {
		t.Fatal("迁移记录被改写", err)
	}
	if matchesMigration(name, legacy, "changed") || matchesMigration("other.sql", legacy, fmt.Sprintf("%x", sha256.Sum256(raw))) {
		t.Fatal("不应接受其他迁移或源码变更")
	}
	if _, err := store.DB.Exec("UPDATE schema_migrations SET checksum='changed' WHERE name=?", name); err != nil {
		t.Fatal(err)
	}
	if store.Ready(ctx) == nil || store.Migrate(ctx) == nil {
		t.Fatal("不应接受未知摘要")
	}
}

func TestUpgradeAgentConversations(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "conversations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	all := store.migrations
	store.migrations = all[:19]
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('user','user','unused','analyst',0)`); err != nil {
		t.Fatal(err)
	}
	store.migrations = all
	if store.Ready(ctx) == nil {
		t.Fatal("升级前应拒绝就绪")
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := store.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM users WHERE id='user') AND NOT EXISTS(SELECT 1 FROM agent_conversations)`).Scan(&ok); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestUpgradeInvestigations(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	all := store.migrations
	store.migrations = all[:18]
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	store.migrations = all
	if store.Ready(ctx) == nil {
		t.Fatal("缺少调查迁移")
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := store.DB.QueryRow("SELECT (SELECT count(*) FROM investigations)+(SELECT count(*) FROM investigation_cancellations)").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}

func TestUpgradeNotificationScope(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, filepath.Join(t.TempDir(), "scope.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	all := store.migrations
	for i, m := range all {
		if m.name == "0018_notification_scope.sql" {
			store.migrations = all[:i]
			break
		}
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO notification_configs VALUES(1,1,X'01',1,1,'')`); err != nil {
		t.Fatal(err)
	}
	store.migrations = all
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if err := store.DB.QueryRow(`SELECT sealed=X'01' AND enabled=1 AND severities='["critical","high"]' AND detection_types='["count","distinct","sequence"]' FROM notification_configs WHERE revision=1`).Scan(&ok); err != nil || !ok {
		t.Fatal("旧配置升级失败", err)
	}
}
