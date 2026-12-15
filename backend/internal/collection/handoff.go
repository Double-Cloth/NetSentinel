package collection

import (
	"bytes"
	"context"
	"database/sql"
	"regexp"
	"strconv"
)

type generationMarker struct {
	current, previous, anchor string
	end                       int64
}

var handoffSyntax = regexp.MustCompile(`^handoff-v1 ([A-Za-z0-9_-]{1,64}) ([A-Za-z0-9_-]{1,64}) (0|[1-9][0-9]{0,18}) ([0-9a-f]{64})\n?$`)

func parseMarker(raw []byte, allow bool) (generationMarker, error) {
	if generationSyntax.Match(raw) {
		return generationMarker{current: string(bytes.TrimSuffix(raw, []byte{'\n'}))}, nil
	}
	fields := handoffSyntax.FindSubmatch(raw)
	if !allow || fields == nil || bytes.Equal(fields[1], fields[2]) {
		return generationMarker{}, problem("SOURCE_GENERATION_INVALID")
	}
	end, err := strconv.ParseInt(string(fields[3]), 10, 64)
	if err != nil {
		return generationMarker{}, problem("SOURCE_GENERATION_INVALID")
	}
	return generationMarker{current: string(fields[1]), previous: string(fields[2]), end: end, anchor: string(fields[4])}, nil
}

func readGeneration(reader remoteReader, config entry) (generationMarker, error) {
	file, err := reader.OpenRegular(config.GenerationPath)
	if err != nil {
		return generationMarker{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return generationMarker{}, err
	}
	if info.Size() < 1 || info.Size() > 256 {
		return generationMarker{}, problem("SOURCE_GENERATION_INVALID")
	}
	raw, err := readAt(file, 0, info.Size())
	if err != nil {
		return generationMarker{}, err
	}
	return parseMarker(raw, config.AllowHandoff)
}

// 只改变本次远端读取的起点，提交时仍用领取到的旧断点做条件更新。
func (m generationMarker) start(source Source) (int64, int64, error) {
	if m.current == source.Generation || (source.Generation == "" && m.previous == "") {
		return source.NextOffset, source.NextLine, nil
	}
	if m.previous == "" {
		return 0, 0, problem("SOURCE_GENERATION_CHANGED")
	}
	if m.previous != source.Generation || m.end != source.NextOffset || m.anchor != source.anchor {
		return 0, 0, problem("SOURCE_HANDOFF_MISMATCH")
	}
	return 0, 1, nil
}

// 入库前识别已用代次，避免由批次约束先报出笼统的提交错误。事务内复核时排除本次首批。
func (m generationMarker) checkUnused(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, sourceID, batchID string) error {
	var used bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM collection_generations WHERE source_id=? AND generation=?)
		OR EXISTS(SELECT 1 FROM collection_batches WHERE source_id=? AND generation=? AND dataset_id<>?)`,
		sourceID, m.current, sourceID, m.current, batchID).Scan(&used); err != nil {
		return err
	}
	if used {
		return problem("SOURCE_HANDOFF_MISMATCH")
	}
	return nil
}

// 与新断点、首批数据及分析意图共用事务，空读也必须登记交接。
func (m generationMarker) record(ctx context.Context, tx *sql.Tx, source Source, batchID string) error {
	if m.current == source.Generation || source.Generation == "" {
		var matches bool
		err := tx.QueryRowContext(ctx, `SELECT COALESCE((
			SELECT IFNULL(previous_generation,'')=? AND IFNULL(previous_end_offset,0)=? AND IFNULL(previous_anchor_hash,'')=?
			FROM collection_generations WHERE source_id=? AND generation=?), ?)`,
			m.previous, m.end, m.anchor, source.ID, m.current, m.previous == "").Scan(&matches)
		if err != nil {
			return err
		}
		if !matches {
			return problem("SOURCE_HANDOFF_MISMATCH")
		}
		return nil
	}
	if err := m.checkUnused(ctx, tx, source.ID, batchID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO collection_generations(source_id,generation,ordinal)
		SELECT ?,?,0 WHERE NOT EXISTS(SELECT 1 FROM collection_generations WHERE source_id=?)`, source.ID, source.Generation, source.ID); err != nil {
		return err
	}
	insert, err := tx.ExecContext(ctx, `INSERT INTO collection_generations(source_id,generation,ordinal,previous_generation,previous_end_offset,previous_anchor_hash)
		SELECT source_id,?,ordinal+1,generation,?,? FROM collection_generations WHERE source_id=? AND generation=?`,
		m.current, m.end, m.anchor, source.ID, source.Generation)
	if err != nil {
		return err
	}
	if n, err := insert.RowsAffected(); err != nil || n != 1 {
		return problem("SOURCE_HANDOFF_MISMATCH")
	}
	return nil
}
