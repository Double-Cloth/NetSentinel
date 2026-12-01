package dataset

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Double-Cloth/NetSentinel/engine/event"
)

var ErrFilter = errors.New("查询参数无效")

type Page[T any] struct {
	Items   []T  `json:"items"`
	Limit   int  `json:"limit"`
	Offset  int  `json:"offset"`
	HasMore bool `json:"has_more"`
}

type Filter struct {
	Limit, Offset                        int
	Source, IP, Username, Classification string
	LogSourceID                          string
	FromUS, ToUS                         *int64
}

func (f Filter) valid() bool {
	return f.Limit >= 1 && f.Limit <= 100 && f.Offset >= 0 && f.Offset <= 1000000 &&
		len(f.LogSourceID) <= 64 && len(f.IP) <= 64 && len(f.Username) <= 8192 &&
		(f.Source == "" || f.Source == "ssh" || f.Source == "nginx") &&
		(f.Classification == "" || f.Classification == "event" || f.Classification == "error" || f.Classification == "ignored") &&
		(f.FromUS == nil || f.ToUS == nil || *f.FromUS <= *f.ToUS)
}

func (s *Service) List(ctx context.Context, f Filter) (Page[Dataset], error) {
	page := Page[Dataset]{Items: []Dataset{}, Limit: f.Limit, Offset: f.Offset}
	if !f.valid() {
		return page, ErrFilter
	}
	query := `SELECT ` + columnsWithBatch + ` FROM datasets LEFT JOIN collection_batches b ON b.dataset_id = datasets.id WHERE 1=1`
	args := []any{}
	if f.Source != "" {
		query += ` AND format LIKE ?`
		args = append(args, f.Source+"_%")
	}
	if f.LogSourceID != "" {
		query += ` AND b.source_id = ?`
		args = append(args, f.LogSourceID)
	}
	query += ` ORDER BY created_at DESC, id LIMIT ? OFFSET ?`
	args = append(args, f.Limit+1, f.Offset)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		d, err := scanDatasetWithBatch(rows)
		if err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, d)
	}
	return page, rows.Err()
}

const columnsWithBatch = columns + `, COALESCE(b.source_id,''), COALESCE(b.generation,''), COALESCE(b.start_offset,0), COALESCE(b.end_offset,0), COALESCE(b.first_line,0)`

func scanDatasetWithBatch(row scanner) (Dataset, error) {
	var d Dataset
	var b Batch
	err := row.Scan(&d.ID, &d.Digest, &d.Format, &d.SourceHost, &d.ParserVersion, &d.Year, &d.Timezone,
		&d.Status, &d.TotalLines, &d.ValidLines, &d.IgnoredLines, &d.ErrorLines, &d.CreatedAt,
		&b.SourceID, &b.Generation, &b.StartOffset, &b.EndOffset, &b.FirstLine)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	if b.SourceID != "" {
		d.Batch = &b
	}
	return d, err
}

func (s *Service) Events(ctx context.Context, id string, f Filter) (Page[event.Event], error) {
	page := Page[event.Event]{Items: []event.Event{}, Limit: f.Limit, Offset: f.Offset}
	if !f.valid() {
		return page, ErrFilter
	}
	if _, err := s.Get(ctx, id); err != nil {
		return page, err
	}
	conditions, args := []string{"dataset_id = ?"}, []any{id}
	for _, item := range []struct{ column, value string }{{"source", f.Source}, {"src_ip", f.IP}, {"username", f.Username}} {
		if item.value != "" {
			conditions = append(conditions, item.column+" = ?")
			args = append(args, item.value)
		}
	}
	if f.FromUS != nil {
		conditions = append(conditions, "event_time_us >= ?")
		args = append(args, *f.FromUS)
	}
	if f.ToUS != nil {
		conditions = append(conditions, "event_time_us <= ?")
		args = append(args, *f.ToUS)
	}
	args = append(args, f.Limit+1, f.Offset)
	rows, err := s.db.QueryContext(ctx, `SELECT event_json FROM events WHERE `+strings.Join(conditions, " AND ")+` ORDER BY event_index LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.HasMore = true
			break
		}
		var e event.Event
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			return page, err
		}
		page.Items = append(page.Items, e)
	}
	return page, rows.Err()
}

type Line struct {
	LineNo         int64  `json:"line_no"`
	ByteOffset     int64  `json:"byte_offset"`
	ByteLength     int64  `json:"byte_length"`
	RawHash        string `json:"raw_hash"`
	Classification string `json:"classification"`
	Code           string `json:"code,omitempty"`
}

func (s *Service) Lines(ctx context.Context, id string, f Filter) (Page[Line], error) {
	page := Page[Line]{Items: []Line{}, Limit: f.Limit, Offset: f.Offset}
	if !f.valid() {
		return page, ErrFilter
	}
	if _, err := s.Get(ctx, id); err != nil {
		return page, err
	}
	query := `SELECT line_no,byte_offset+COALESCE(b.start_offset,0),byte_length,raw_lines.raw_hash,classification,code FROM raw_lines
		JOIN source_files ON source_files.id = raw_lines.file_id LEFT JOIN collection_batches b ON b.dataset_id=source_files.dataset_id WHERE source_files.dataset_id = ?`
	args := []any{id}
	if f.Classification != "" {
		query += ` AND classification = ?`
		args = append(args, f.Classification)
	}
	args = append(args, f.Limit+1, f.Offset)
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY line_no LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var l Line
		if err := rows.Scan(&l.LineNo, &l.ByteOffset, &l.ByteLength, &l.RawHash, &l.Classification, &l.Code); err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, l)
	}
	return page, rows.Err()
}

type RawLine struct {
	Line
	Text string `json:"text"`
}

func (s *Service) RawLine(ctx context.Context, id string, lineNo int64) (RawLine, error) {
	var line RawLine
	var name, digest string
	var size, startOffset int64
	err := s.db.QueryRowContext(ctx, `SELECT storage_name,source_files.raw_hash,byte_size,line_no,byte_offset,byte_length,
		raw_lines.raw_hash,classification,code,COALESCE(b.start_offset,0) FROM raw_lines JOIN source_files ON source_files.id = raw_lines.file_id
		LEFT JOIN collection_batches b ON b.dataset_id=source_files.dataset_id WHERE source_files.dataset_id = ? AND line_no = ?`, id, lineNo).Scan(&name, &digest, &size, &line.LineNo,
		&line.ByteOffset, &line.ByteLength, &line.RawHash, &line.Classification, &line.Code, &startOffset)
	if errors.Is(err, sql.ErrNoRows) {
		return line, ErrNotFound
	}
	if err != nil {
		return line, err
	}
	if err := ctx.Err(); err != nil {
		return line, err
	}
	raw, err := s.readRaw(name, digest, size)
	if err != nil {
		return line, err
	}
	if line.ByteOffset < 0 || line.ByteLength < 1 || line.ByteOffset > int64(len(raw)) || line.ByteLength > int64(len(raw))-line.ByteOffset {
		return line, ErrIntegrity
	}
	part := raw[line.ByteOffset : line.ByteOffset+line.ByteLength]
	if hash(part) != line.RawHash {
		return line, ErrIntegrity
	}
	line.Text = string(part)
	line.ByteOffset += startOffset
	return line, ctx.Err()
}
