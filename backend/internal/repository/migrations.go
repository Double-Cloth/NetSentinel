package repository

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/migrations"
)

type migration struct{ name, checksum, statement string }

// 嵌入文件按文件名有序且随二进制固定。只缓存源码，数据库记录每次检查都重新读取。
func loadMigrations() ([]migration, error) {
	entries, err := migrations.Files.ReadDir(".")
	if err != nil {
		return nil, err
	}
	files := make([]migration, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}
		raw, err := migrations.Files.ReadFile(name)
		if err != nil {
			return nil, err
		}
		files = append(files, migration{name, fmt.Sprintf("%x", sha256.Sum256(raw)), string(raw)})
	}
	return files, nil
}

type migrationReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// 已执行的迁移必须是嵌入清单的连续前缀，禁止在后续迁移已执行时补跑中间缺项。
func (s *Store) appliedMigrations(ctx context.Context, db migrationReader) (int, error) {
	rows, err := db.QueryContext(ctx, "SELECT name,checksum FROM schema_migrations ORDER BY name")
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	applied := 0
	for rows.Next() {
		var name, checksum string
		if err := rows.Scan(&name, &checksum); err != nil {
			return 0, err
		}
		if applied >= len(s.migrations) {
			return 0, fmt.Errorf("数据库迁移版本高于当前应用")
		}
		expected := s.migrations[applied]
		if name != expected.name {
			return 0, fmt.Errorf("数据库迁移缺失或顺序异常，预期 %s", expected.name)
		}
		if !matchesMigration(name, checksum, expected.checksum) {
			return 0, fmt.Errorf("迁移 %s 摘要发生变化", name)
		}
		applied++
	}
	return applied, rows.Err()
}

// 仅兼容已核实的 0012 Windows 换行版本，同时锁定当前源码摘要，保留历史记录。
func matchesMigration(name, stored, current string) bool {
	return stored == current || (name == "0012_dataset_deletions.sql" &&
		stored == "246e3ad7de26c092d7b9cc7fcc35733025a1fb6230fc56b740db365db1a27487" &&
		current == "7ec37431a7b824395e1880ead4940f427302285505c290ce9eb56d54c0eff8a2")
}

// Migrate 在一个事务内校验历史迁移摘要并应用新增迁移。
func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY, checksum TEXT NOT NULL, applied_at INTEGER NOT NULL
	)`); err != nil {
		return err
	}
	applied, err := s.appliedMigrations(ctx, tx)
	if err != nil {
		return err
	}
	for _, file := range s.migrations[applied:] {
		if _, err := tx.ExecContext(ctx, file.statement); err != nil {
			return fmt.Errorf("迁移 %s 失败: %w", file.name, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations(name, checksum, applied_at) VALUES (?, ?, ?)", file.name, file.checksum, time.Now().UnixMicro()); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Ready(ctx context.Context) error {
	applied, err := s.appliedMigrations(ctx, s.DB)
	if err != nil {
		return err
	}
	if applied != len(s.migrations) {
		return fmt.Errorf("数据库迁移未完成")
	}
	return nil
}
