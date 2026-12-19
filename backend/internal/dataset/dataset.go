// Package dataset 发布补录文件的不可变快照，并提供有界查询与证据读取。
package dataset

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/parser"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

const MaxBytes = 4 * 1024 * 1024

var (
	ErrNotFound   = errors.New("数据集或原始行不存在")
	ErrIntegrity  = errors.New("原始文件缺失或校验失败")
	ErrDeleted    = errors.New("相同输入的数据集已删除，无法重复补录")
	ErrBusy       = errors.New("导入正在进行，请稍后重试")
	ErrPermission = errors.New("仅启用的管理员可管理数据集")
)

type Input struct {
	Format     string `json:"format"`
	SourceHost string `json:"source_host"`
	Year       int    `json:"year,omitempty"`
	Timezone   string `json:"timezone,omitempty"`
}

type Batch struct {
	SourceID    string `json:"source_id"`
	Generation  string `json:"generation"`
	StartOffset int64  `json:"start_offset"`
	EndOffset   int64  `json:"end_offset"`
	FirstLine   int64  `json:"first_line"`
}

type Dataset struct {
	DisplayName   string `json:"display_name"`
	RowVersion    int64  `json:"row_version"`
	Deleted       bool   `json:"deleted,omitempty"`
	Batch         *Batch `json:"batch,omitempty"`
	ID            string `json:"id"`
	Digest        string `json:"digest"`
	Format        string `json:"format"`
	SourceHost    string `json:"source_host"`
	ParserVersion string `json:"parser_version"`
	Year          int    `json:"year,omitempty"`
	Timezone      string `json:"timezone,omitempty"`
	Status        string `json:"status"`
	TotalLines    int    `json:"total_lines"`
	ValidLines    int    `json:"valid_lines"`
	IgnoredLines  int    `json:"ignored_lines"`
	ErrorLines    int    `json:"error_lines"`
	CreatedAt     int64  `json:"created_at_us"`
}

type ImportResult struct {
	Dataset Dataset `json:"dataset"`
	Reused  bool    `json:"reused"`
}

type Service struct {
	publishing sync.RWMutex
	db         *sql.DB
	directory  string
	slots      chan struct{}
	onReady    func(context.Context, *sql.Tx, Dataset) error
}

func NewService(db *sql.DB, dataDir string, onReady ...func(context.Context, *sql.Tx, Dataset) error) (*Service, error) {
	directory := filepath.Join(dataDir, "raw")
	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, err
	}
	if err := syncDirectory(dataDir); err != nil {
		return nil, err
	}
	s := &Service{db: db, directory: directory, slots: make(chan struct{}, 2)}
	if len(onReady) > 1 {
		return nil, errors.New("只允许一个数据集发布回调")
	}
	if len(onReady) == 1 {
		s.onReady = onReady[0]
	}
	return s, nil
}

func hash(raw []byte) string { value := sha256.Sum256(raw); return hex.EncodeToString(value[:]) }

const columns = `id, digest, format, source_host, parser_version, year, timezone, status,
	total_lines, valid_lines, ignored_lines, error_lines, created_at`

type scanner interface{ Scan(...any) error }

// Import 先持久化原文，再将全部解析结果和审计置于同一事务；不暴露 importing 中间态。
func (s *Service) Import(ctx context.Context, input Input, raw []byte, actorID, requestID string) (ImportResult, error) {
	return s.publish(ctx, input, raw, nil, actorID, requestID, nil)
}

// PublishBatch 让采集方在数据集发布事务内提交断点及采集记录。
func (s *Service) PublishBatch(ctx context.Context, input Input, raw []byte, batch Batch, finish func(context.Context, *sql.Tx, Dataset) error) error {
	if finish == nil || batch.StartOffset < 0 || batch.EndOffset <= batch.StartOffset || batch.FirstLine < 1 ||
		batch.EndOffset-batch.StartOffset != int64(len(raw)) || len(raw) == 0 || raw[len(raw)-1] != '\n' {
		return ErrIntegrity
	}
	_, err := s.publish(ctx, input, raw, &batch, "", "", finish)
	return err
}

func (s *Service) publish(ctx context.Context, input Input, raw []byte, batch *Batch, actorID, requestID string, finish func(context.Context, *sql.Tx, Dataset) error) (ImportResult, error) {
	s.publishing.RLock()
	defer s.publishing.RUnlock()
	if batch == nil {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		default:
			return ImportResult{}, ErrBusy
		}
	}
	if len(raw) > MaxBytes {
		return ImportResult{}, &parser.Error{Code: "INPUT_LIMIT_EXCEEDED", Pointer: "/file"}
	}
	if input.Format != "ssh_rfc3164" && (input.Year != 0 || input.Timezone != "") {
		return ImportResult{}, &parser.Error{Code: "CONFIG_INVALID", Pointer: "/config"}
	}
	rawHash := hash(raw)
	identity, err := json.Marshal(struct {
		Input         Input  `json:"input"`
		RawHash       string `json:"raw_hash"`
		ParserVersion string `json:"parser_version"`
		Batch         *Batch `json:"batch,omitempty"`
	}{input, rawHash, parser.Version, batch})
	if err != nil {
		return ImportResult{}, err
	}
	d := Dataset{Batch: batch, Digest: hash(identity), Format: input.Format, SourceHost: input.SourceHost,
		ParserVersion: parser.Version, Year: input.Year, Timezone: input.Timezone}
	// 重复补录不再解析或写入临时副本。预查未命中也可能有并发发布，最终仍由唯一约束裁决。
	var reused bool
	if batch == nil {
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM datasets WHERE digest=?)`, d.Digest).Scan(&reused); err != nil {
			return ImportResult{}, err
		}
	}
	var parsed parser.Result
	var fileID, name string
	keep := false
	if reused {
		if err := parser.ValidateSource(input.Format, input.SourceHost, input.Year, input.Timezone); err != nil {
			return ImportResult{}, err
		}
	} else {
		d.ID, fileID = rand.Text(), rand.Text()
		config := parser.Config{Format: input.Format, SourceHost: input.SourceHost, Year: input.Year, Timezone: input.Timezone,
			DatasetID: d.ID, FileID: fileID, AllowFinalLine: batch == nil, MaxBytes: MaxBytes}
		if batch != nil {
			config.FirstLine = batch.FirstLine
		}
		parsed, err = parser.Parse(ctx, bytes.NewReader(raw), config)
		if err != nil {
			return ImportResult{}, err
		}
		d.TotalLines, d.ValidLines, d.IgnoredLines, d.ErrorLines = len(parsed.Lines), parsed.Valid, parsed.Ignored, parsed.ErrorLines
		d.CreatedAt, d.Status = time.Now().UTC().UnixMicro(), "failed"
		if parsed.Valid > 0 {
			d.Status = "ready"
		}
		name = fileID + ".raw"
		if err := s.writeRaw(name, raw); err != nil {
			return ImportResult{}, err
		}
		defer func() {
			if !keep {
				os.Remove(filepath.Join(s.directory, name))
			}
		}()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ImportResult{}, err
	}
	defer tx.Rollback()
	if batch == nil {
		if err := requireAdmin(ctx, tx, actorID); err != nil {
			return ImportResult{}, err
		}
	}
	if !reused {
		insert, err := tx.ExecContext(ctx, `INSERT INTO datasets (`+columns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)
			ON CONFLICT(digest) DO NOTHING`, d.ID, d.Digest, d.Format, d.SourceHost, d.ParserVersion, d.Year, d.Timezone,
			d.Status, d.TotalLines, d.ValidLines, d.IgnoredLines, d.ErrorLines, d.CreatedAt)
		if err != nil {
			return ImportResult{}, err
		}
		n, err := insert.RowsAffected()
		if err != nil {
			return ImportResult{}, err
		}
		reused = n == 0
	}
	if reused {
		if batch != nil {
			return ImportResult{}, ErrIntegrity
		}
		d, err = scanDatasetWithBatch(tx.QueryRowContext(ctx, datasetDetail+` WHERE datasets.digest = ?`, d.Digest))
		if err != nil {
			return ImportResult{}, err
		}
		if d.Deleted {
			return ImportResult{}, ErrDeleted
		}
		var oldName, oldHash string
		var oldSize int64
		if err := tx.QueryRowContext(ctx, `SELECT storage_name, raw_hash, byte_size FROM source_files WHERE dataset_id = ?`, d.ID).Scan(&oldName, &oldHash, &oldSize); err != nil {
			return ImportResult{}, err
		}
		if oldHash != rawHash || oldSize != int64(len(raw)) {
			return ImportResult{}, ErrIntegrity
		}
		if _, err := s.verifyRaw(ctx, oldName, oldHash, oldSize, 0, 0); err != nil {
			return ImportResult{}, err
		}
	} else {
		if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO source_files(id,dataset_id,storage_name,raw_hash,byte_size) VALUES (?,?,?,?,?)`, fileID, d.ID, name, rawHash, len(raw)); err != nil {
			return ImportResult{}, err
		}
		if err := insertParsed(ctx, tx, d.ID, fileID, parsed); err != nil {
			return ImportResult{}, err
		}
	}
	if batch != nil {
		if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO collection_batches VALUES(?,?,?,?,?,?)`, d.ID, batch.SourceID, batch.Generation, batch.StartOffset, batch.EndOffset, batch.FirstLine); err != nil {
			return ImportResult{}, err
		}
		if err := finish(ctx, tx, d); err != nil {
			return ImportResult{}, err
		}
	}
	if s.onReady != nil {
		if err := s.onReady(ctx, tx, d); err != nil {
			return ImportResult{}, err
		}
	}
	if batch == nil {
		action := "dataset.import"
		if reused {
			action = "dataset.reuse"
		}
		change, _ := json.Marshal(map[string]any{"digest": d.Digest, "status": d.Status, "total_lines": d.TotalLines})
		if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
			VALUES (?,?,?,'dataset',?,?,?,'success',?)`, rand.Text(), actorID, action, d.ID, requestID, string(change), time.Now().UTC().UnixMicro()); err != nil {
			return ImportResult{}, err
		}
	}
	// Commit 错误可能需要人工恢复，保留原文以免误删已提交对象。
	keep = !reused
	if err := tx.Commit(); err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Dataset: d, Reused: reused}, nil
}

func (s *Service) writeRaw(name string, raw []byte) (err error) {
	path := filepath.Join(s.directory, name)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer func() {
		file.Close()
		if err != nil {
			os.Remove(path)
		}
	}()
	if _, err = file.Write(raw); err != nil {
		return err
	}
	if err = file.Sync(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return syncDirectory(s.directory)
}

// Linux 部署同步目录项；Windows 不支持目录 Sync。
func syncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// verifyRaw 流式校验完整对象，同时截取同一遍读到的字节。重复补录只需校验，传入零长度。
func (s *Service) verifyRaw(ctx context.Context, name, digest string, size, offset, length int64) ([]byte, error) {
	if !rawObjectName.MatchString(name) || size < 0 || size > MaxBytes ||
		offset < 0 || offset > size || length < 0 || length > parser.MaxLineBytes || length > size-offset {
		return nil, ErrIntegrity
	}
	path := filepath.Join(s.directory, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return nil, ErrIntegrity
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrIntegrity
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, ErrIntegrity
	}
	h := sha256.New()
	part := make([]byte, length)
	buffer := make([]byte, min(size, 64*1024))
	for pos := int64(0); pos < size; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		chunk := buffer[:min(int64(len(buffer)), size-pos)]
		if _, err := io.ReadFull(file, chunk); err != nil {
			return nil, ErrIntegrity
		}
		h.Write(chunk)
		end := pos + int64(len(chunk))
		left, right := max(pos, offset), min(end, offset+length)
		if left < right {
			copy(part[left-offset:], chunk[left-pos:right-pos])
		}
		pos = end
	}
	var extra [1]byte
	if n, err := file.Read(extra[:]); n != 0 || err != io.EOF || hex.EncodeToString(h.Sum(nil)) != digest {
		return nil, ErrIntegrity
	}
	return part, nil
}

var rawObjectName = regexp.MustCompile("^[A-Z2-7]{26}[.]raw$")

// RecoverRaw 在单实例启动时清理由中断事务留下的未引用原文对象。
func (s *Service) RecoverRaw(ctx context.Context) error {
	s.publishing.Lock()
	defer s.publishing.Unlock()
	entries, err := os.ReadDir(s.directory)
	if err != nil {
		return err
	}
	candidates := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() && rawObjectName.MatchString(entry.Name()) {
			candidates[entry.Name()] = struct{}{}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	// 一次读取全部引用（含逻辑删除的数据集），完整读取成功后才允许移除孤立文件。
	rows, err := s.db.QueryContext(ctx, `SELECT storage_name FROM source_files`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return err
		}
		delete(candidates, name)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for name := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := os.Remove(filepath.Join(s.directory, name)); err != nil {
			return err
		}
	}
	if len(candidates) > 0 {
		return syncDirectory(s.directory)
	}
	return nil
}

const datasetDetail = `SELECT ` + columnsWithBatch + ` FROM datasets
	LEFT JOIN dataset_labels l ON l.dataset_id=datasets.id LEFT JOIN collection_batches b ON b.dataset_id=datasets.id`

func (s *Service) Get(ctx context.Context, id string) (Dataset, error) {
	return scanDatasetWithBatch(s.db.QueryRowContext(ctx, datasetDetail+` WHERE datasets.id = ?`, id))
}

func requireAdmin(ctx context.Context, tx *sql.Tx, actorID string) error {
	var allowed int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE id = ? AND role = 'admin' AND enabled = 1`, actorID).Scan(&allowed); err != nil {
		return err
	}
	if allowed != 1 {
		return ErrPermission
	}
	return nil
}

// Delete 仅移出可用数据集，保留历史证据和采集回放所需的不可变输入。
func (s *Service) Delete(ctx context.Context, id, actorID, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actorID); err != nil {
		return err
	}
	var deleted bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM dataset_deletions WHERE dataset_id=datasets.id)
		FROM datasets WHERE id=?`, id).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil || deleted {
		return err
	}
	now := time.Now().UTC().UnixMicro()
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO dataset_deletions(dataset_id,deleted_at) VALUES (?,?)`, id, now); err != nil {
		return err
	}
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
 VALUES (?,?,'dataset.delete','dataset',?,?,'{"deleted":true}','success',?)`, rand.Text(), actorID, id, requestID, now); err != nil {
		return err
	}
	return tx.Commit()
}

var ErrLabelVersion = errors.New("数据集名称已更新，请刷新后核对")

// Rename 只修改显示名称，解析配置、原文摘要和快照均不变化。
func (s *Service) Rename(ctx context.Context, id, name string, version int64, actor, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = requireAdmin(ctx, tx, actor); err != nil {
		return err
	}
	var current int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(l.row_version,0) FROM active_datasets d LEFT JOIN dataset_labels l ON l.dataset_id=d.id WHERE d.id=?`, id).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if current != version {
		return ErrLabelVersion
	}
	err = repository.ExecRows(ctx, tx, 1, `INSERT INTO dataset_labels(dataset_id,display_name,row_version) VALUES(?,?,1)
 ON CONFLICT(dataset_id) DO UPDATE SET display_name=excluded.display_name,row_version=row_version+1`, id, name)
	if err != nil {
		return err
	}
	err = repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
 VALUES (?,?,'dataset.rename','dataset',?,?,json_object('row_version',?),'success',?)`, rand.Text(), actor, id, requestID, current+1, time.Now().UnixMicro())
	if err != nil {
		return err
	}
	return tx.Commit()
}
