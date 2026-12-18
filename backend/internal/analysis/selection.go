package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

var ErrRuleLimit = fmt.Errorf("每个任务最多可运行 %d 条规则", engine.MaxRulesPerRun)

type Snapshot struct {
	DatasetID       string            `json:"dataset_id"`
	DatasetDigest   string            `json:"dataset_digest"`
	ParserVersion   string            `json:"parser_version"`
	Rule            rule.Snapshot     `json:"rule,omitzero"`
	Rules           []rule.Snapshot   `json:"rules,omitempty"`
	EngineBuild     string            `json:"engine_build"`
	OrderingVersion string            `json:"ordering_version"`
	Options         engine.RunOptions `json:"run_options"`
	SourceScope     *SourceScope      `json:"source_scope,omitempty"`
}

// 序号 0 沿用同代次 v2 快照，省略新字段以保留旧任务摘要。
type SourceScope struct {
	SourceID   string `json:"source_id"`
	Generation string `json:"generation"`
	EndOffset  int64  `json:"end_offset"`
	Ordinal    int64  `json:"ordinal,omitempty"`
}

func (s SourceScope) datasetID() string {
	if s.Ordinal > 0 {
		return "source-scope-v3:" + s.SourceID + ":" + s.Generation
	}
	return "source-scope-v2:" + s.SourceID + ":" + s.Generation
}

func (s SourceScope) ordering() string {
	if s.Ordinal > 0 {
		return "event-time-generation-offset-v3"
	}
	return "event-time-source-offset-v2"
}

const generationJoin = ` LEFT JOIN collection_generations g
	ON g.source_id=b.source_id AND g.generation=b.generation`
const sourceBatches = `collection_batches b` + generationJoin

func scanScope(row scanner) (SourceScope, error) {
	var scope SourceScope
	err := row.Scan(&scope.SourceID, &scope.Generation, &scope.EndOffset, &scope.Ordinal)
	return scope, err
}

const scopeQuery = `SELECT b.source_id,b.generation,b.end_offset,COALESCE(g.ordinal,0) FROM ` + sourceBatches + ` WHERE b.dataset_id=?`

// 已封存前代不可再追加。目标代次只读到快照截止位置，不包含其后的新批次或新代次。
func (s SourceScope) bounds() (string, []any) {
	if s.Ordinal == 0 {
		return `b.source_id=? AND b.generation=? AND b.end_offset<=?`, []any{s.SourceID, s.Generation, s.EndOffset}
	}
	return `b.source_id=? AND (g.ordinal<? OR (g.ordinal=? AND b.generation=? AND b.end_offset<=?))`,
		[]any{s.SourceID, s.Ordinal, s.Ordinal, s.Generation, s.EndOffset}
}

func (s SourceScope) countEvents(ctx context.Context, tx *sql.Tx) (int, error) {
	where, args := s.bounds()
	var total int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM `+sourceBatches+` JOIN events e ON e.dataset_id=b.dataset_id WHERE `+where, args...).Scan(&total)
	return total, err
}

// 单规则沿用旧快照布局，保留已排队任务、历史重跑和自动意图的摘要。
func (s Snapshot) selectedRules() []rule.Snapshot {
	if s.Rules != nil {
		return s.Rules
	}
	return []rule.Snapshot{s.Rule}
}

type RuleRef struct {
	RuleID  string `json:"rule_id"`
	Version int    `json:"version"`
}

func manualRequestHash(datasetID string, refs []RuleRef) (string, error) {
	if refs != nil && len(refs) == 0 {
		return "", ErrInput
	}
	if len(refs) > engine.MaxRulesPerRun {
		return "", ErrRuleLimit
	}
	ordered := slices.Clone(refs)
	slices.SortFunc(ordered, func(a, b RuleRef) int { return strings.Compare(a.RuleID, b.RuleID) })
	for i, ref := range ordered {
		if ref.Version < 1 || ref.RuleID == "" || (i > 0 && ref.RuleID == ordered[i-1].RuleID) {
			return "", ErrInput
		}
	}
	raw, err := json.Marshal(struct {
		DatasetID string
		Rules     []RuleRef
	}{datasetID, ordered})
	if err != nil {
		return "", err
	}
	return hash(raw), nil
}

func (s *Service) snapshot(d dataset.Dataset, selected []rule.Snapshot) Snapshot {
	options := engine.DefaultOptions()
	options.MaxEvents, options.MaxFindings, options.MaxEvidenceRefs = 100000, 2000, 20000
	snapshot := Snapshot{DatasetID: d.ID, DatasetDigest: d.Digest, ParserVersion: d.ParserVersion, EngineBuild: s.build, OrderingVersion: "event-time-line-v1", Options: options}
	if len(selected) == 1 {
		snapshot.Rule = selected[0]
	} else {
		snapshot.Rules = selected
	}
	return snapshot
}

// selectRules 在输入或任务的写事务内选定版本；显式复核可以指定已停用规则的历史版本。
func selectRules(ctx context.Context, tx *sql.Tx, format, host string, refs []RuleRef) ([]rule.Snapshot, error) {
	source, _, _ := strings.Cut(format, "_")
	query := `SELECT v.spec_json,v.version,v.spec_hash,v.engine_semantics_version FROM rule_versions v `
	args := []any{}
	if refs == nil {
		query += `JOIN rule_states s ON s.rule_id=v.rule_id AND s.latest_version=v.version AND s.deleted=0
            LEFT JOIN host_rules h ON h.source_host=? AND h.source=?
            WHERE ` + effectiveRule + ` AND `
		args = append(args, host, source)
	} else {
		raw, err := json.Marshal(refs)
		if err != nil {
			return nil, err
		}
		query += `JOIN json_each(?) wanted ON json_extract(wanted.value,'$.rule_id')=v.rule_id AND json_extract(wanted.value,'$.version')=v.version WHERE `
		args = append(args, string(raw))
	}
	query += `json_extract(v.spec_json,'$.source')=? ORDER BY v.rule_id LIMIT ?`
	rows, err := tx.QueryContext(ctx, query, append(args, source, engine.MaxRulesPerRun+1)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var selected []rule.Snapshot
	for rows.Next() {
		var entry rule.Snapshot
		var spec string
		if err := rows.Scan(&spec, &entry.Version, &entry.SpecHash, &entry.SemanticsVersion); err != nil {
			return nil, err
		}
		if entry.SemanticsVersion != rule.SemanticsVersion {
			return nil, ErrEngineVersion
		}
		entry.Spec = json.RawMessage(spec)
		selected = append(selected, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(selected) > engine.MaxRulesPerRun {
		return nil, ErrRuleLimit
	}
	if refs != nil && len(selected) != len(refs) {
		return nil, ErrInput
	}
	return selected, nil
}
