package dataset

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/parser"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

// 分块只减少 SQL 编译与调用次数。所有块仍由发布事务一起提交，先写行再写引用行的事件。
const insertBatchSize = 64

func insertParsed(ctx context.Context, tx *sql.Tx, datasetID, fileID string, parsed parser.Result) error {
	const line = "(?,?,?,?,?,?,?)"
	const event = "(?,?,?,?,?,?,?,?,?,?)"
	args := make([]any, 0, min(insertBatchSize, len(parsed.Lines))*10)
	for lines := range slices.Chunk(parsed.Lines, insertBatchSize) {
		args = args[:0]
		for _, l := range lines {
			args = append(args, fileID, l.LineNo, l.ByteOffset, l.ByteLength, l.RawHash, l.Classification, l.Code)
		}
		query := "INSERT INTO raw_lines VALUES " + line + strings.Repeat(","+line, len(lines)-1)
		if err := repository.ExecRows(ctx, tx, len(lines), query, args...); err != nil {
			return err
		}
	}
	for events := range slices.Chunk(parsed.Events, insertBatchSize) {
		args = args[:0]
		for _, e := range events {
			payload, err := json.Marshal(e)
			if err != nil {
				return err
			}
			username := ""
			if e.User != nil {
				username = e.User.Name
			}
			args = append(args, e.ID, datasetID, e.Index, e.TimeUS, e.Source, e.SrcIP, username, fileID, e.RawRef.LineNo, string(payload))
		}
		query := "INSERT INTO events VALUES " + event + strings.Repeat(","+event, len(events)-1)
		if err := repository.ExecRows(ctx, tx, len(events), query, args...); err != nil {
			return err
		}
	}
	return nil
}
