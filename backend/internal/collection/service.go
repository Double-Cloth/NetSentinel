// Package collection 负责部署授权日志源、持久调度和只读拉取。
package collection

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/backend/internal/parser"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

type problem string

func (p problem) Error() string { return string(p) }

var (
	ErrNotFound    = errors.New("日志源或采集记录不存在")
	ErrPermission  = errors.New("仅启用的管理员可管理日志源")
	ErrVersion     = errors.New("来源配置已更新，请刷新后重试")
	ErrBusy        = errors.New("此来源已有采集或连接测试，请等待结束")
	ErrPending     = errors.New("请先配置连接或绑定授权条目")
	ErrDisabled    = errors.New("请先启用日志源")
	ErrBound       = errors.New("此连接目标或授权条目已绑定其他主机")
	ErrIdempotency = errors.New("此幂等键已用于另一请求")
)

type InputError struct{ Path string }

func (e *InputError) Error() string { return "日志源参数无效" }

type Input struct {
	Connection *Connection `json:"connection,omitempty"`
	Replace    bool        `json:"replace_source,omitempty"`
	Name       string      `json:"name"`
	Format     string      `json:"format"`
	Year       int         `json:"year,omitempty"`
	Timezone   string      `json:"timezone,omitempty"`
	Interval   int         `json:"interval_seconds"`
	Enabled    bool        `json:"enabled"`
}

type Source struct {
	Input
	ID                         string   `json:"id"`
	Version                    int64    `json:"row_version"`
	Health                     string   `json:"health"`
	LastSuccess                *int64   `json:"last_success_at_us"`
	LastSuccessAge             *int64   `json:"last_success_age_us"`
	NextAt                     *int64   `json:"next_collection_at_us"`
	LastError                  *Failure `json:"last_error"`
	NextOffset                 int64    `json:"next_offset"`
	NextLine                   int64    `json:"next_line"`
	Generation                 string   `json:"generation,omitempty"`
	ref, binding, anchor, code string
	connection                 sql.NullString
	backlogged                 bool
}

type Failure struct {
	Code    string `json:"code"`
	Phase   string `json:"phase"`
	Message string `json:"message"`
}

func failure(code string) *Failure {
	var phase, message string
	switch code {
	case "":
		return nil
	case "SOURCE_CONFIG_INVALID":
		phase, message = "authorize", "连接授权缺失或已变更，请核对目标范围和密钥文件"
	case "SOURCE_CONFIG_CHANGED":
		phase, message = "authorize", "来源配置已更新，本次执行未提交"
	case "SOURCE_UNREACHABLE":
		phase, message = "connect", "无法连接授权日志源"
	case "SOURCE_HOST_KEY_MISMATCH":
		phase, message = "connect", "主机公钥与部署固定的公钥不一致"
	case "SOURCE_AUTH_FAILED":
		phase, message = "connect", "只读账号验证失败"
	case "SOURCE_TIMEOUT":
		phase, message = "pull", "读取超时，请检查来源后重试"
	case "SOURCE_PATH_DENIED":
		phase, message = "pull", "授权路径拒绝访问或包含非普通文件"
	case "SOURCE_FILE_UNAVAILABLE":
		phase, message = "pull", "授权文件不可读或已消失"
	case "SOURCE_GENERATION_INVALID":
		phase, message = "pull", "文件代次标识无效"
	case "SOURCE_GENERATION_CHANGED":
		phase, message = "pull", "文件代次已变化，请按部署说明恢复或新建来源"
	case "SOURCE_HANDOFF_MISMATCH":
		phase, message = "pull", "代次交接与已提交断点或历史不符，请核对前代文件和交接标识"
	case "SOURCE_CURSOR_MISMATCH":
		phase, message = "pull", "文件已截断或断点内容不匹配"
	case "SOURCE_LINE_TOO_LONG":
		phase, message = "parse", "日志单行超过 64 KiB 上限"
	case "SOURCE_RESOURCE_LIMIT":
		phase, message = "parse", "日志解析超过本次采集预算"
	case "SOURCE_EVENT_TIME_REGRESSED":
		phase, message = "parse", "新批次事件时间早于已发布事件，断点未推进，请核对来源时间顺序"
	case "SOURCE_INTERRUPTED":
		phase, message = "pull", "执行被中断，可从上次提交的断点重试"
	case "SOURCE_QUEUE_FULL":
		phase, message = "commit", "分析队列已满，本次批次未提交"
	case "RULE_LIMIT_EXCEEDED":
		phase, message = "commit", "此来源启用的规则超过单次分析上限，请管理员调整后重试"
	case "ENGINE_VERSION_UNAVAILABLE":
		phase, message = "commit", "当前引擎不支持选中的规则语义版本，请检查发布版本后重试"
	default:
		phase, message = "commit", "批次或断点保存失败，请重试"
	}
	return &Failure{code, phase, message}
}

func validName(name string) bool {
	return name == strings.TrimSpace(name) && name != "" && len(name) <= 128 && utf8.ValidString(name) && strings.IndexFunc(name, unicode.IsControl) == -1
}

func (input Input) validate() error {
	if !validName(input.Name) {
		return &InputError{"/name"}
	}
	if input.Interval < 30 || input.Interval > 3600 {
		return &InputError{"/interval_seconds"}
	}
	var p *parser.Error
	if err := parser.ValidateSource(input.Format, input.Name, input.Year, input.Timezone); errors.As(err, &p) {
		return &InputError{p.Pointer}
	}
	return nil
}

type Service struct {
	db       *sql.DB
	datasets *dataset.Service
	entries  map[string]entry
	access   access
	dial     func(context.Context, entry) (remoteReader, error)
	now      func() time.Time
	wake     chan struct{}
}

func NewService(db *sql.DB, datasets *dataset.Service, directory, allowed string) (*Service, error) {
	entries, err := loadEntries(directory)
	if err != nil {
		return nil, err
	}
	access, err := loadAccess(directory, allowed)
	if err != nil {
		return nil, err
	}
	return &Service{db: db, access: access, datasets: datasets, entries: entries, dial: dialRemote, now: time.Now, wake: make(chan struct{}, 2)}, nil
}

type Option struct {
	Ref   string `json:"source_ref"`
	Label string `json:"label"`
}

func (s *Service) Options(ctx context.Context) ([]Option, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT source_ref,binding_hash FROM log_sources
        WHERE source_ref NOT GLOB 'deleted:*' AND source_ref NOT GLOB 'pending:*'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bound := make(map[string]bool)
	for rows.Next() {
		var ref, binding string
		if err := rows.Scan(&ref, &binding); err != nil {
			return nil, err
		}
		bound[ref] = true
		bound[":"+binding] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	options := make([]Option, 0, len(s.entries))
	for _, entry := range s.entries {
		if bound[entry.Ref] || bound[":"+entry.binding] {
			continue
		}
		options = append(options, Option{entry.Ref, entry.Label})
	}
	slices.SortFunc(options, func(a, b Option) int { return strings.Compare(a.Ref, b.Ref) })
	return options, nil
}

const sourceColumns = `id,source_ref,binding_hash,name,format,year,timezone,interval_seconds,enabled,row_version,
	last_success_at,next_at,last_error,backlogged,file_generation,next_offset,next_line,anchor_hash,connection_json`

type scanner interface{ Scan(...any) error }

func scanSource(row scanner, now int64) (Source, error) {
	var s Source
	err := row.Scan(&s.ID, &s.ref, &s.binding, &s.Name, &s.Format, &s.Year, &s.Timezone, &s.Interval, &s.Enabled, &s.Version,
		&s.LastSuccess, &s.NextAt, &s.code, &s.backlogged, &s.Generation, &s.NextOffset, &s.NextLine, &s.anchor, &s.connection)
	if errors.Is(err, sql.ErrNoRows) {
		return s, ErrNotFound
	}
	if err != nil {
		return s, err
	}
	s.LastError = failure(s.code)
	if s.LastSuccess != nil && now >= *s.LastSuccess {
		age := now - *s.LastSuccess
		s.LastSuccessAge = &age
	}
	switch {
	case strings.HasPrefix(s.ref, deletedPrefix):
		s.Health = "deleted"
	case strings.HasPrefix(s.ref, pendingPrefix):
		s.Health = "pending"
	case !s.Enabled:
		s.Health = "disabled"
	case s.LastError != nil:
		s.Health = "failed"
	case s.backlogged || (s.NextAt != nil && now > *s.NextAt+int64(time.Duration(s.Interval)*time.Second/time.Microsecond)):
		s.Health = "backlogged"
	case s.LastSuccess == nil:
		s.Health = "uncollected"
	default:
		s.Health = "healthy"
	}
	return s, nil
}

func (s *Service) Get(ctx context.Context, id string) (Source, error) {
	return scanSource(s.db.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources WHERE id=?`, id), s.now().UnixMicro())
}

type SourceFilter struct {
	Attention              bool
	Search, Health, Format string
}

func (s *Service) List(ctx context.Context, limit, offset int, f SourceFilter) (pagination.Page[Source], error) {
	page := pagination.New[Source](limit, offset)
	if !pagination.Valid(limit, offset) {
		return page, &InputError{"/limit"}
	}
	now := s.now().UnixMicro()
	if !slices.Contains([]string{"", "pending", "disabled", "failed", "backlogged", "uncollected", "healthy"}, f.Health) ||
		!slices.Contains([]string{"", "ssh_rfc3339", "ssh_rfc3164", "nginx_combined", "nginx_json_v1"}, f.Format) {
		return page, &InputError{"/filter"}
	}
	// 健康度与 scanSource 共用查询时刻，先筛选和排序，再分页。
	query := `WITH sources AS (SELECT *, CASE WHEN source_ref GLOB 'pending:*' THEN 'pending'
 WHEN enabled=0 THEN 'disabled' WHEN last_error<>'' THEN 'failed'
 WHEN backlogged=1 OR next_at+interval_seconds*1000000<? THEN 'backlogged'
 WHEN last_success_at IS NULL THEN 'uncollected' ELSE 'healthy' END AS health
 FROM log_sources WHERE source_ref NOT GLOB 'deleted:*')
 SELECT ` + sourceColumns + ` FROM sources WHERE 1=1`
	args := []any{now}
	if f.Health != "" {
		query += " AND health=?"
		args = append(args, f.Health)
	}
	if f.Format != "" {
		query += " AND format=?"
		args = append(args, f.Format)
	}
	if f.Search != "" {
		query += " AND (instr(lower(name),lower(?))>0 OR id=?)"
		args = append(args, f.Search, f.Search)
	}
	query += " ORDER BY "
	if f.Attention {
		query += `CASE health WHEN 'failed' THEN 0 WHEN 'backlogged' THEN 1 WHEN 'uncollected' THEN 2 WHEN 'healthy' THEN 3 ELSE 4 END,`
	}
	rows, err := s.db.QueryContext(ctx, query+"name,id LIMIT ? OFFSET ?", append(args, limit+1, offset)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		source, err := scanSource(rows, now)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, source)
	}
	return page, rows.Err()
}

// 冒号不属于部署授权 ID 的字符集。占位值保留来源 ID，且不占用真实授权。
const (
	pendingPrefix = "pending:"
	deletedPrefix = "deleted:"
)

func (s *Service) Create(ctx context.Context, ref string, input Input, actor, requestID, key string) (Source, error) {
	identity := struct {
		Ref   string
		Input Input
	}{ref, input}
	result, err := accept(ctx, s.db, actor, "create", key, identity, func(tx *sql.Tx) (Source, error) {
		if input.Replace {
			return Source{}, &InputError{"/replace_source"}
		}
		return s.insert(ctx, tx, ref, input, actor, requestID, "")
	})
	if err == nil {
		s.notify()
	}
	return result, err
}

func (s *Service) insert(ctx context.Context, tx *sql.Tx, ref string, input Input, actor, requestID, previous string) (Source, error) {
	if err := input.validate(); err != nil {
		return Source{}, err
	}
	id := rand.Text()
	src := Source{ID: id, Health: "pending", ref: pendingPrefix + id}
	src.binding = digest([]byte(src.ref))
	if err := s.configure(ctx, tx, &src, ref, input); err != nil {
		return Source{}, err
	}
	now := s.now().UnixMicro()
	var due *int64
	if input.Enabled {
		due = &now
	}
	err := repository.ExecRows(ctx, tx, 1, `INSERT INTO log_sources(id,source_ref,binding_hash,name,format,year,timezone,interval_seconds,enabled,row_version,next_at,connection_json)
        VALUES(?,?,?,?,?,?,?,?,?,1,?,?)`, id, src.ref, src.binding, input.Name, input.Format, input.Year, input.Timezone, input.Interval, input.Enabled, due, src.connection)
	if err != nil {
		return Source{}, err
	}
	change := map[string]any{"row_version": 1, "authorized": ref != "" || input.Connection != nil, "direct": input.Connection != nil, "enabled": input.Enabled, "format": input.Format, "interval_seconds": input.Interval}
	if previous != "" {
		change["previous_source_id"] = previous
	}
	if err := audit(ctx, tx, actor, requestID, "source.create", id, "success", change); err != nil {
		return Source{}, err
	}
	return scanSource(tx.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources WHERE id=?`, id), now)
}

func (s *Service) Update(ctx context.Context, id, ref string, input Input, version int64, actor, requestID string) (Source, error) {
	if version < 1 {
		return Source{}, &InputError{"/row_version"}
	}
	if err := input.validate(); err != nil {
		return Source{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Source{}, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return Source{}, err
	}
	now := s.now().UnixMicro()
	current, err := scanSource(tx.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources WHERE id=?`, id), now)
	if err != nil {
		return Source{}, err
	}
	if current.Health == "deleted" {
		return Source{}, ErrNotFound
	}
	if current.Version != version {
		return Source{}, ErrVersion
	}
	err = s.configure(ctx, tx, &current, ref, input)
	if errors.Is(err, ErrReplace) && input.Replace && !input.Enabled {
		// 更换已建立断点的目标时保留旧来源，禁止把新文件拼接到原分析范围。
		if err := archive(ctx, tx, current, actor, requestID); err != nil {
			return Source{}, err
		}
		next, err := s.insert(ctx, tx, ref, input, actor, requestID, id)
		if err != nil {
			return Source{}, err
		}
		return next, tx.Commit()
	}
	if err != nil {
		return Source{}, err
	}
	if input.Replace {
		return Source{}, &InputError{"/replace_source"}
	}
	due := current.NextAt
	if !input.Enabled {
		due = nil
	} else if due == nil || current.Interval != input.Interval {
		due = &now
	}
	write, err := tx.ExecContext(ctx, `UPDATE log_sources SET source_ref=?,binding_hash=?,connection_json=?,name=?,format=?,year=?,timezone=?,interval_seconds=?,enabled=?,row_version=row_version+1,next_at=? WHERE id=? AND NOT EXISTS (SELECT 1 FROM log_sources WHERE source_ref=? AND id<>?)`,
		current.ref, current.binding, current.connection, input.Name, input.Format, input.Year, input.Timezone, input.Interval, input.Enabled, due, id, current.ref, id)
	if err != nil {
		return Source{}, err
	}
	if n, err := write.RowsAffected(); err != nil {
		return Source{}, err
	} else if n == 0 {
		return Source{}, ErrBound
	}
	if err := audit(ctx, tx, actor, requestID, "source.update", id, "success", map[string]any{"row_version": version + 1, "bound_now": ref != "", "connection_updated": input.Connection != nil, "enabled": input.Enabled, "format": input.Format, "interval_seconds": input.Interval}); err != nil {
		return Source{}, err
	}
	updated, err := scanSource(tx.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources WHERE id=?`, id), now)
	if err != nil {
		return Source{}, err
	}
	if err := tx.Commit(); err != nil {
		return Source{}, err
	}
	s.notify()
	return updated, nil
}

// Delete 保留历史批次和尝试的外键。活动尝试结束前不释放绑定，避免重复拉取。
func (s *Service) Delete(ctx context.Context, id string, version int64, actor, requestID string) error {
	if version < 1 {
		return &InputError{"/row_version"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return err
	}
	current, err := scanSource(tx.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources WHERE id=?`, id), s.now().UnixMicro())
	if err != nil || current.Health == "deleted" {
		return err
	}
	if current.Version != version {
		return ErrVersion
	}
	if err := archive(ctx, tx, current, actor, requestID); err != nil {
		return err
	}
	return tx.Commit()
}

func archive(ctx context.Context, tx *sql.Tx, current Source, actor, requestID string) error {
	id, version := current.ID, current.Version
	result, err := tx.ExecContext(ctx, `UPDATE log_sources SET enabled=0,next_at=NULL,source_ref=?,row_version=row_version+1
		WHERE id=? AND NOT EXISTS (SELECT 1 FROM collection_attempts WHERE source_id=? AND status IN ('queued','running'))`,
		deletedPrefix+id, id, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrBusy
	}
	if err := audit(ctx, tx, actor, requestID, "source.delete", id, "success", map[string]any{"row_version": version + 1, "was_enabled": current.Enabled}); err != nil {
		return err
	}
	return nil
}

type Accepted struct {
	ID string `json:"attempt_id"`
}

func (s *Service) Submit(ctx context.Context, id, kind string, version int64, actor, requestID, key string) (Accepted, error) {
	result, err := accept(ctx, s.db, actor, kind+"/"+id, key, version, func(tx *sql.Tx) (Accepted, error) {
		if version < 1 {
			return Accepted{}, &InputError{"/row_version"}
		}
		now := s.now().UnixMicro()
		source, err := scanSource(tx.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources WHERE id=?`, id), now)
		if err != nil {
			return Accepted{}, err
		}
		if source.Health == "deleted" {
			return Accepted{}, ErrNotFound
		}
		if source.Version != version {
			return Accepted{}, ErrVersion
		}
		if source.Health == "pending" {
			return Accepted{}, ErrPending
		}
		if kind == "retry" && !source.Enabled {
			return Accepted{}, ErrDisabled
		}
		attemptID := rand.Text()
		insert, err := tx.ExecContext(ctx, `INSERT INTO collection_attempts(id,source_id,source_version,kind,status,actor_id,request_id,created_at)
			VALUES(?,?,?,?,'queued',?,?,?) ON CONFLICT DO NOTHING`, attemptID, id, version, kind, actor, requestID, now)
		if err != nil {
			return Accepted{}, err
		}
		n, err := insert.RowsAffected()
		if err != nil {
			return Accepted{}, err
		}
		if n != 1 {
			return Accepted{}, ErrBusy
		}
		err = audit(ctx, tx, actor, requestID, "source."+kind, id, "success", map[string]any{"attempt_id": attemptID, "row_version": version})
		return Accepted{attemptID}, err
	})
	if err == nil {
		s.notify()
	}
	return result, err
}

func accept[T any](ctx context.Context, db *sql.DB, actor, operation, key string, input any, perform func(*sql.Tx) (T, error)) (T, error) {
	var output T
	if len(key) < 8 || !referenceSyntax.MatchString(key) {
		return output, &InputError{"/idempotency_key"}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return output, err
	}
	requestHash := digest(raw)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return output, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return output, err
	}
	var oldHash, oldResponse string
	err = tx.QueryRowContext(ctx, `SELECT request_hash,response_json FROM collection_requests WHERE actor_id=? AND operation=? AND request_key=?`, actor, operation, key).Scan(&oldHash, &oldResponse)
	if err == nil {
		if oldHash != requestHash {
			return output, ErrIdempotency
		}
		err = json.Unmarshal([]byte(oldResponse), &output)
		return output, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return output, err
	}
	output, err = perform(tx)
	if err != nil {
		return output, err
	}
	response, err := json.Marshal(output)
	if err != nil {
		return output, err
	}
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO collection_requests VALUES(?,?,?,?,?)`, actor, operation, key, requestHash, string(response)); err != nil {
		return output, err
	}
	return output, tx.Commit()
}

func requireAdmin(ctx context.Context, tx *sql.Tx, id string) error {
	var allowed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND role='admin' AND enabled=1)`, id).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrPermission
	}
	return nil
}

func audit(ctx context.Context, tx *sql.Tx, actor, requestID, action, id, result string, change any) error {
	var actorID *string
	if actor != "" {
		actorID = &actor
	}
	raw, err := json.Marshal(change)
	if err != nil {
		return err
	}
	return repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
		VALUES(?,?,?,'log_source',?,?,?,?,?)`, rand.Text(), actorID, action, id, requestID, string(raw), result, time.Now().UnixMicro())
}

func (s *Service) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
