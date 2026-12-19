// Package repository 负责 SQLite 连接、迁移和持久化边界。
package repository

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

type Store struct {
	DB         *sql.DB
	migrations []migration
}

// ExecRows 用于必须写足指定行数的事务步骤。被触发器跳过的写入也应使调用方回滚。
func ExecRows(ctx context.Context, tx *sql.Tx, expected int, query string, args ...any) error {
	return execRows(ctx, tx, expected, nil, query, args...)
}

// ExecOne 用于条件写入。只有影响行数不等于一时才返回指定的业务冲突，数据库错误原样返回。
func ExecOne(ctx context.Context, tx *sql.Tx, conflict error, query string, args ...any) error {
	return execRows(ctx, tx, 1, conflict, query, args...)
}

func execRows(ctx context.Context, tx *sql.Tx, expected int, conflict error, query string, args ...any) error {
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(expected) {
		if conflict != nil {
			return conflict
		}
		return fmt.Errorf("事务应写入 %d 行，实际写入 %d 行", expected, n)
	}
	return nil
}

func Open(ctx context.Context, path string) (*Store, error) {
	files, err := loadMigrations()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	file, err := os.OpenFile(absolute, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	// SQLite URI 的 Windows 驱动器路径需要前置斜线。
	uriPath := filepath.ToSlash(absolute)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := url.URL{Scheme: "file", Path: uriPath}
	query := uri.Query()
	query.Add("_pragma", "foreign_keys(1)")
	query.Add("_pragma", "busy_timeout(5000)")
	uri.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	store := &Store{DB: db, migrations: files}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	var mode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil || mode != "wal" {
		db.Close()
		return nil, fmt.Errorf("无法启用 SQLite WAL: %v", err)
	}
	return store, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func WritableDirectory(directory string) error {
	file, err := os.CreateTemp(directory, ".ready-*")
	if err != nil {
		return err
	}
	name := file.Name()
	if err := file.Close(); err != nil {
		os.Remove(name)
		return err
	}
	return os.Remove(name)
}
