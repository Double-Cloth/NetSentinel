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

// SourceScope 固定采集批次任务的来源代次和已发布字节前缀；旧快照不含此字段，继续按单批次回放。
type SourceScope struct {
	SourceID   string `json:"source_id"`
	Generation string `json:"generation"`
	EndOffset  int64  `json:"end_offset"`
}

func (s SourceScope) datasetID() string {
	return "source-scope-v2:" + s.SourceID + ":" + s.Generation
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
func selectRules(ctx context.Context, tx *sql.Tx, format string, refs []RuleRef) ([]rule.Snapshot, error) {
	source, _, _ := strings.Cut(format, "_")
	query := `SELECT v.spec_json,v.version,v.spec_hash,v.engine_semantics_version FROM rule_versions v `
	args := []any{}
	if refs == nil {
		query += `JOIN rule_states s ON s.rule_id=v.rule_id AND s.latest_version=v.version AND s.enabled=1 `
	} else {
		raw, err := json.Marshal(refs)
		if err != nil {
			return nil, err
		}
		query += `JOIN json_each(?) wanted ON json_extract(wanted.value,'$.rule_id')=v.rule_id AND json_extract(wanted.value,'$.version')=v.version `
		args = append(args, string(raw))
	}
	query += `WHERE json_extract(v.spec_json,'$.source')=? ORDER BY v.rule_id LIMIT ?`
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
