package collection

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/backend/internal/parser"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

const maxLine = parser.MaxLineBytes
const anchorSize = 4096
const maxBatchLines = 100000

type Attempt struct {
	ID         string        `json:"id"`
	SourceID   string        `json:"source_id"`
	Version    int64         `json:"source_row_version"`
	Kind       string        `json:"kind"`
	Status     string        `json:"status"`
	CreatedAt  int64         `json:"created_at_us"`
	FinishedAt *int64        `json:"finished_at_us"`
	BatchID    *string       `json:"batch_id"`
	Consumed   int64         `json:"consumed_bytes"`
	Valid      int           `json:"valid_lines"`
	Ignored    int           `json:"ignored_lines"`
	Invalid    int           `json:"error_lines"`
	Error      *Failure      `json:"error"`
	Preview    []PreviewLine `json:"preview,omitempty"`
	actor      *string
	requestID  string
}

type PreviewLine struct {
	Line   int64  `json:"line_no"`
	Status string `json:"status"`
	Code   string `json:"code,omitempty"`
}

const attemptColumns = `id,source_id,source_version,kind,status,created_at,finished_at,batch_id,consumed_bytes,valid_lines,ignored_lines,error_lines,error_code,actor_id,request_id`

func scanAttempt(row scanner, preview bool) (Attempt, error) {
	var a Attempt
	var sample *string
	var code string
	fields := []any{&a.ID, &a.SourceID, &a.Version, &a.Kind, &a.Status, &a.CreatedAt, &a.FinishedAt, &a.BatchID, &a.Consumed, &a.Valid, &a.Ignored, &a.Invalid, &code, &a.actor, &a.requestID}
	if preview {
		fields = append(fields, &sample)
	}
	err := row.Scan(fields...)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if err != nil {
		return a, err
	}
	a.Error = failure(code)
	if sample != nil {
		err = json.Unmarshal([]byte(*sample), &a.Preview)
	}
	return a, err
}

type AttemptFilter struct {
	Kind, Status string
	From, To     *int64
}

func (s *Service) Attempts(ctx context.Context, id string, limit, offset int, f AttemptFilter) (pagination.Page[Attempt], error) {
	page := pagination.New[Attempt](limit, offset)
	if !pagination.Valid(limit, offset) {
		return page, &InputError{"/limit"}
	}
	if _, err := s.Get(ctx, id); err != nil {
		return page, err
	}
	if !slices.Contains([]string{"", "test", "retry", "scheduled"}, f.Kind) || !slices.Contains([]string{"", "queued", "running", "failed", "succeeded"}, f.Status) {
		return page, &InputError{"/filter"}
	}
	query := `SELECT ` + attemptColumns + ` FROM collection_attempts WHERE source_id=?`
	args := []any{id}
	if f.Kind != "" {
		query += " AND kind=?"
		args = append(args, f.Kind)
	}
	if f.Status != "" {
		query += " AND status=?"
		args = append(args, f.Status)
	}
	if f.From != nil {
		query += " AND created_at>=?"
		args = append(args, *f.From)
	}
	if f.To != nil {
		query += " AND created_at<=?"
		args = append(args, *f.To)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY created_at DESC,id LIMIT ? OFFSET ?", append(args, limit+1, offset)...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		a, err := scanAttempt(rows, false)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, a)
	}
	return page, rows.Err()
}

func (s *Service) Attempt(ctx context.Context, id, attemptID string, admin bool) (Attempt, error) {
	columns := attemptColumns
	now := s.now()
	args := []any{}
	if admin {
		columns += `,CASE WHEN finished_at >= ? THEN preview_json END`
		args = append(args, now.Add(-10*time.Minute).UnixMicro())
	}
	args = append(args, id, attemptID)
	return scanAttempt(s.db.QueryRowContext(ctx, `SELECT `+columns+` FROM collection_attempts WHERE source_id=? AND id=?`, args...), admin)
}

type job struct {
	Source  Source
	Attempt Attempt
}

func (s *Service) Recover(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, `SELECT `+attemptColumns+` FROM collection_attempts WHERE status='running'`)
	if err != nil {
		return err
	}
	var attempts []Attempt
	for rows.Next() {
		a, err := scanAttempt(rows, false)
		if err != nil {
			rows.Close()
			return err
		}
		attempts = append(attempts, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, a := range attempts {
		if err := s.markFailed(ctx, a, "SOURCE_INTERRUPTED"); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) Run(ctx context.Context, logger *slog.Logger) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	done := make(chan struct{}, 2)
	active := 0
	defer func() {
		for active > 0 {
			<-done
			active--
		}
	}()
	for ctx.Err() == nil {
		for active < cap(done) && ctx.Err() == nil {
			j, err := s.claim(ctx)
			if err != nil {
				if ctx.Err() == nil {
					logger.Error("领取采集任务失败", "error", err)
				}
				break
			}
			if j.Attempt.ID == "" {
				break
			}
			active++
			go func() {
				defer func() { done <- struct{}{} }()
				s.execute(ctx, j, logger)
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-done:
			active--
		case <-s.wake:
		case <-ticker.C:
		}
	}
}

func (s *Service) claim(ctx context.Context) (job, error) {
	var j job
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return j, err
	}
	defer tx.Rollback()
	now := s.now().UnixMicro()
	a, err := scanAttempt(tx.QueryRowContext(ctx, `SELECT `+attemptColumns+` FROM collection_attempts WHERE status='queued' ORDER BY created_at,id LIMIT 1`), false)
	switch {
	case errors.Is(err, ErrNotFound):
		source, err := scanSource(tx.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources AS s WHERE enabled=1 AND next_at<=?
			AND NOT EXISTS(SELECT 1 FROM collection_attempts WHERE source_id=s.id AND status IN ('queued','running'))
			ORDER BY next_at,id LIMIT 1`, now), now)
		if errors.Is(err, ErrNotFound) {
			return j, nil
		}
		if err != nil {
			return j, err
		}
		a = Attempt{ID: rand.Text(), SourceID: source.ID, Version: source.Version, Kind: "scheduled", requestID: rand.Text()}
		if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO collection_attempts(id,source_id,source_version,kind,status,request_id,created_at)
			VALUES(?,?,?,'scheduled','running',?,?)`, a.ID, source.ID, source.Version, a.requestID, now); err != nil {
			return j, err
		}
		j.Source = source
	case err != nil:
		return j, err
	default:
		j.Source, err = scanSource(tx.QueryRowContext(ctx, `SELECT `+sourceColumns+` FROM log_sources WHERE id=?`, a.SourceID), now)
		if err != nil {
			return j, err
		}
		if err := repository.ExecRows(ctx, tx, 1, `UPDATE collection_attempts SET status='running' WHERE id=? AND status='queued'`, a.ID); err != nil {
			return j, err
		}
	}
	j.Attempt = a
	return j, tx.Commit()
}

type chunk struct {
	marker           generationMarker
	start, firstLine int64
	anchor           string
	raw              []byte
	backlogged       bool
	preview          []PreviewLine
}

func (s *Service) execute(ctx context.Context, j job, logger *slog.Logger) {
	err := s.process(ctx, j)
	if err == nil {
		return
	}
	code := "SOURCE_COMMIT_FAILED"
	var p problem
	if errors.As(err, &p) {
		code = string(p)
	}
	// 故障写回不能永久占用采集槽。未提交的尝试仍为 running，由启动恢复处理。
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		recordErr := s.markFailed(recordCtx, j.Attempt, code)
		cancel()
		if recordErr == nil {
			return
		}
		if attempt == maxAttempts || ctx.Err() != nil {
			logger.Error("采集失败记录未提交，请修复存储后重启恢复", "attempt_id", j.Attempt.ID, "code", code, "tries", attempt, "error", recordErr)
			return
		}
		logger.Warn("保存采集失败记录失败，将重试", "attempt_id", j.Attempt.ID, "tries", attempt, "error", recordErr)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Duration(attempt) * time.Second):
		}
	}
}

func (s *Service) process(ctx context.Context, j job) error {
	config, ok := s.entries[j.Source.ref]
	if j.Source.connection.Valid {
		c := s.connection(j.Source)
		if c == nil {
			return problem("SOURCE_CONFIG_INVALID")
		}
		var err error
		config, err = s.access.resolve(*c)
		ok = err == nil
	}
	if j.Source.Version != j.Attempt.Version || (!j.Source.Enabled && j.Attempt.Kind != "test") {
		return problem("SOURCE_CONFIG_CHANGED")
	}
	if !ok || config.binding != j.Source.binding {
		return problem("SOURCE_CONFIG_INVALID")
	}
	if j.Attempt.actor != nil {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		err = requireAdmin(ctx, tx, *j.Attempt.actor)
		tx.Rollback()
		if errors.Is(err, ErrPermission) {
			return problem("SOURCE_CONFIG_CHANGED")
		}
		if err != nil {
			return err
		}
	}
	pullCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	result, err := s.pull(pullCtx, j, config)
	if err != nil {
		return err
	}
	if len(result.raw) == 0 || j.Attempt.Kind == "test" {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := s.finish(ctx, tx, j, result, dataset.Dataset{}); err != nil {
			return err
		}
		return tx.Commit()
	}
	input := dataset.Input{Format: j.Source.Format, SourceHost: j.Source.Name, Year: j.Source.Year, Timezone: j.Source.Timezone}
	batch := dataset.Batch{SourceID: j.Source.ID, Generation: result.marker.current, StartOffset: result.start,
		EndOffset: result.start + int64(len(result.raw)), FirstLine: result.firstLine}
	err = s.datasets.PublishBatch(ctx, input, result.raw, batch, func(ctx context.Context, tx *sql.Tx, d dataset.Dataset) error {
		return s.finish(ctx, tx, j, result, d)
	})
	if errors.Is(err, analysis.ErrQueueFull) {
		return problem("SOURCE_QUEUE_FULL")
	}
	if errors.Is(err, analysis.ErrRuleLimit) {
		return problem("RULE_LIMIT_EXCEEDED")
	}
	if errors.Is(err, analysis.ErrEngineVersion) {
		return problem("ENGINE_VERSION_UNAVAILABLE")
	}
	if errors.Is(err, analysis.ErrEventTimeRegressed) {
		return problem("SOURCE_EVENT_TIME_REGRESSED")
	}
	var parseError *parser.Error
	if errors.As(err, &parseError) {
		if parseError.Code == "LINE_TOO_LONG" {
			return problem("SOURCE_LINE_TOO_LONG")
		}
		return problem("SOURCE_RESOURCE_LIMIT")
	}
	return err
}

func (s *Service) pull(ctx context.Context, j job, config entry) (chunk, error) {
	var result chunk
	reader, err := s.dial(ctx, config)
	if err != nil {
		return result, err
	}
	defer reader.Close()
	marker, err := readGeneration(reader, config)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_FILE_UNAVAILABLE")
	}
	test := j.Attempt.Kind == "test"
	result.marker = marker
	if test {
		result.firstLine = 1
	} else {
		result.start, result.firstLine, err = marker.start(j.Source)
		if err != nil {
			return result, err
		}
		if marker.previous != "" && marker.current != j.Source.Generation {
			if err := marker.checkUnused(ctx, s.db, j.Source.ID, ""); err != nil {
				return result, err
			}
		}
	}
	offset := result.start
	file, err := reader.OpenRegular(config.LogPath)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_FILE_UNAVAILABLE")
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_FILE_UNAVAILABLE")
	}
	if info.Size() < offset {
		return result, problem("SOURCE_CURSOR_MISMATCH")
	}
	anchor, err := tail(file, offset)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_CURSOR_MISMATCH")
	}
	if offset > 0 && digest(anchor) != j.Source.anchor {
		return result, problem("SOURCE_CURSOR_MISMATCH")
	}
	maxBytes, maxLines := dataset.MaxBytes, maxBatchLines
	if test {
		maxBytes, maxLines = 256*1024, 100
	}
	toRead := min(info.Size()-offset, int64(maxBytes))
	raw, err := readAt(file, offset, toRead)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_CURSOR_MISMATCH")
	}
	consumed, err := completeBytes(raw, maxLines)
	if err != nil {
		return result, err
	}
	result.raw = raw[:consumed]
	result.backlogged = int64(consumed) < info.Size()-offset && (toRead == int64(maxBytes) || consumed < bytes.LastIndexByte(raw, '\n')+1)
	// 从授权路径重新打开文件，以验证停用换代规范被破坏时的截断或末端替换。
	check, err := reader.OpenRegular(config.LogPath)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_FILE_UNAVAILABLE")
	}
	defer check.Close()
	finalInfo, err := check.Stat()
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_FILE_UNAVAILABLE")
	}
	if finalInfo.Size() < info.Size() {
		return result, problem("SOURCE_CURSOR_MISMATCH")
	}
	prior, err := tail(check, offset)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_CURSOR_MISMATCH")
	}
	end := offset + int64(consumed)
	next, err := tail(check, end)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_CURSOR_MISMATCH")
	}
	var expected []byte
	if len(result.raw) >= anchorSize {
		expected = result.raw[len(result.raw)-anchorSize:]
	} else {
		keep := min(len(anchor), anchorSize-len(result.raw))
		expected = append(append([]byte(nil), anchor[len(anchor)-keep:]...), result.raw...)
	}
	if !bytes.Equal(anchor, prior) || !bytes.Equal(expected, next) {
		return result, problem("SOURCE_CURSOR_MISMATCH")
	}
	// 代次核验覆盖重新打开日志和复读锚点，避免相同内容的换代被误判为续写。
	finalGeneration, err := readGeneration(reader, config)
	if err != nil {
		return result, remoteError(ctx, err, "SOURCE_FILE_UNAVAILABLE")
	}
	if finalGeneration != marker {
		return result, problem("SOURCE_GENERATION_CHANGED")
	}
	result.anchor = digest(next)
	if test && consumed != 0 {
		parsed, err := parser.Parse(ctx, bytes.NewReader(result.raw), parser.Config{
			Format: j.Source.Format, SourceHost: j.Source.Name, Year: j.Source.Year, Timezone: j.Source.Timezone,
			DatasetID: "preview", FileID: "preview", MaxBytes: maxBytes, MaxLines: maxLines,
		})
		if err != nil {
			return chunk{}, problem("SOURCE_RESOURCE_LIMIT")
		}
		for _, line := range parsed.Lines {
			result.preview = append(result.preview, PreviewLine{line.LineNo, line.Classification, line.Code})
		}
	}
	return result, nil
}

func tail(file remoteFile, end int64) ([]byte, error) {
	length := min(end, int64(anchorSize))
	return readAt(file, end-length, length)
}

func readAt(file remoteFile, offset, length int64) ([]byte, error) {
	buffer := make([]byte, length)
	if length == 0 {
		return buffer, nil
	}
	n, err := file.ReadAt(buffer, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if int64(n) != length {
		return nil, io.ErrUnexpectedEOF
	}
	return buffer, nil
}

func completeBytes(raw []byte, limit int) (int, error) {
	used := 0
	for lines := 0; used < len(raw) && lines < limit; lines++ {
		index := bytes.IndexByte(raw[used:], '\n')
		if index+1 > maxLine || (index < 0 && len(raw)-used >= maxLine) {
			return 0, problem("SOURCE_LINE_TOO_LONG")
		}
		if index < 0 {
			break
		}
		used += index + 1
	}
	return used, nil
}

func (s *Service) finish(ctx context.Context, tx *sql.Tx, j job, result chunk, d dataset.Dataset) error {
	var version int64
	var enabled bool
	if err := tx.QueryRowContext(ctx, `SELECT row_version,enabled FROM log_sources WHERE id=?`, j.Source.ID).Scan(&version, &enabled); err != nil {
		return err
	}
	test := j.Attempt.Kind == "test"
	if version != j.Attempt.Version || (!enabled && !test) {
		return problem("SOURCE_CONFIG_CHANGED")
	}
	now := s.now()
	var id *string
	if d.ID != "" {
		id = &d.ID
	}
	var preview *string
	if test {
		raw, err := json.Marshal(result.preview)
		if err != nil {
			return err
		}
		encoded := string(raw)
		preview = &encoded
	} else {
		if err := result.marker.record(ctx, tx, j.Source, d.ID); err != nil {
			return err
		}
		update, err := tx.ExecContext(ctx, `UPDATE log_sources SET file_generation=?,next_offset=?,next_line=?,anchor_hash=?,
			next_at=?,last_success_at=?,last_error='',backlogged=? WHERE id=? AND row_version=? AND file_generation=? AND next_offset=? AND next_line=? AND anchor_hash=?`,
			result.marker.current, result.start+int64(len(result.raw)), result.firstLine+int64(d.TotalLines), result.anchor,
			now.Add(time.Duration(j.Source.Interval)*time.Second).UnixMicro(), now.UnixMicro(), result.backlogged,
			j.Source.ID, version, j.Source.Generation, j.Source.NextOffset, j.Source.NextLine, j.Source.anchor)
		if err != nil {
			return err
		}
		if n, err := update.RowsAffected(); err != nil || n != 1 {
			return problem("SOURCE_CURSOR_MISMATCH")
		}
	}
	used := len(result.raw)
	if test {
		used = 0
	}
	update, err := tx.ExecContext(ctx, `UPDATE collection_attempts SET status='succeeded',finished_at=?,batch_id=?,consumed_bytes=?,
		valid_lines=?,ignored_lines=?,error_lines=?,preview_json=? WHERE id=? AND status='running'`,
		now.UnixMicro(), id, used, d.ValidLines, d.IgnoredLines, d.ErrorLines, preview, j.Attempt.ID)
	if err != nil {
		return err
	}
	if n, err := update.RowsAffected(); err != nil || n != 1 {
		return problem("SOURCE_CONFIG_CHANGED")
	}
	if preview != nil {
		if _, err := tx.ExecContext(ctx, `UPDATE collection_attempts SET preview_json=NULL WHERE preview_json IS NOT NULL AND finished_at<?`, now.Add(-10*time.Minute).UnixMicro()); err != nil {
			return err
		}
	}
	change := map[string]any{"attempt_id": j.Attempt.ID, "batch_id": id, "consumed_bytes": used}
	if !test && result.marker.previous != "" && result.marker.current != j.Source.Generation {
		change["previous_generation"], change["previous_end_offset"] = j.Source.Generation, j.Source.NextOffset
		change["generation"], change["next_offset"] = result.marker.current, len(result.raw)
	}
	return audit(ctx, tx, actor(j.Attempt), j.Attempt.requestID, "source."+j.Attempt.Kind+".finished", j.Source.ID, "success", change)
}

func (s *Service) markFailed(ctx context.Context, a Attempt, code string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.now()
	update, err := tx.ExecContext(ctx, `UPDATE collection_attempts SET status='failed',finished_at=?,error_code=? WHERE id=? AND status='running'`, now.UnixMicro(), code, a.ID)
	if err != nil {
		return err
	}
	n, err := update.RowsAffected()
	if err != nil || n == 0 {
		return err
	}
	if a.Kind != "test" {
		if _, err := tx.ExecContext(ctx, `UPDATE log_sources SET last_error=?,backlogged=0,next_at=?+interval_seconds*1000000
			WHERE id=? AND row_version=? AND enabled=1`, code, now.UnixMicro(), a.SourceID, a.Version); err != nil {
			return err
		}
	}
	if err := audit(ctx, tx, actor(a), a.requestID, "source."+a.Kind+".finished", a.SourceID, "failure", map[string]string{"attempt_id": a.ID, "error_code": code}); err != nil {
		return err
	}
	return tx.Commit()
}

func actor(a Attempt) string {
	if a.actor == nil {
		return ""
	}
	return *a.actor
}
