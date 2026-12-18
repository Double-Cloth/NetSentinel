package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

// 采集与补录共用不可变的来源主机名。相同主机可分别配置 SSH 和 Nginx。
const ruleHosts = `SELECT name AS source_host, substr(format,1,instr(format,'_')-1) AS source
 FROM log_sources WHERE source_ref NOT GLOB 'deleted:*'
 UNION SELECT source_host,substr(format,1,instr(format,'_')-1) FROM active_datasets`

// 规则预览和任务排队使用相同的选择条件。停用全部不能回退到默认规则。
const effectiveRule = `CASE WHEN h.row_version IS NULL THEN s.enabled
 ELSE s.rule_id IN (SELECT value FROM json_each(h.rule_ids)) END`

type RuleHost struct {
	Host   string `json:"source_host"`
	Source string `json:"source"`
}

func (s *Service) RuleHosts(ctx context.Context, search string, limit, offset int) (pagination.Page[RuleHost], error) {
	page := pagination.New[RuleHost](limit, offset)
	if !pagination.Valid(limit, offset) || len(search) > 256 {
		return page, ErrHostRules
	}
	rows, err := s.db.QueryContext(ctx, `SELECT source_host,source FROM (`+ruleHosts+`)
 WHERE instr(lower(source_host),lower(?))>0 ORDER BY source_host,source LIMIT ? OFFSET ?`, search, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		var host RuleHost
		if err := rows.Scan(&host.Host, &host.Source); err != nil {
			return page, err
		}
		page.Items = append(page.Items, host)
	}
	return page, rows.Err()
}

var ErrHostRules = errors.New("请核对主机、日志类型和所选规则，每种日志最多选择 100 条已发布规则。")
var ErrHostChanged = errors.New("主机设置或可选规则已经变化，请刷新后核对选择。")

type HostRule struct {
	ID      string `json:"rule_id"`
	Name    string `json:"name"`
	Version int    `json:"version"`
	Enabled bool   `json:"enabled"`
}

type HostSelection struct {
	RuleHost
	RowVersion int64      `json:"row_version"`
	Catalog    string     `json:"catalog"`
	Rules      []HostRule `json:"rules"`
}

func readHostSelection(ctx context.Context, tx *sql.Tx, host RuleHost) (HostSelection, error) {
	out := HostSelection{RuleHost: host, Rules: []HostRule{}}
	if host.Host == "" || len(host.Host) > 8192 || (host.Source != "ssh" && host.Source != "nginx") {
		return out, ErrHostRules
	}
	err := tx.QueryRowContext(ctx, `SELECT COALESCE(h.row_version,0) FROM (`+ruleHosts+`) x
 LEFT JOIN host_rules h USING(source_host,source) WHERE x.source_host=? AND x.source=?`, host.Host, host.Source).Scan(&out.RowVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return out, ErrHostRules
	}
	if err != nil {
		return out, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT s.rule_id,json_extract(v.spec_json,'$.name'),s.latest_version,`+effectiveRule+`
 FROM rule_states s JOIN rule_versions v ON v.rule_id=s.rule_id AND v.version=s.latest_version
 LEFT JOIN host_rules h ON h.source_host=? AND h.source=?
 WHERE s.deleted=0 AND json_extract(v.spec_json,'$.source')=? ORDER BY s.rule_id`, host.Host, host.Source, host.Source)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var r HostRule
		if err := rows.Scan(&r.ID, &r.Name, &r.Version, &r.Enabled); err != nil {
			return out, err
		}
		out.Rules = append(out.Rules, r)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	// 绑定读取时的主机与可用版本，避免用户在另一个标签页发布后误用新规则。
	raw, err := json.Marshal(out)
	out.Catalog = hash(raw)
	return out, err
}

func (s *Service) HostSelection(ctx context.Context, host RuleHost) (HostSelection, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return HostSelection{}, err
	}
	defer tx.Rollback()
	return readHostSelection(ctx, tx, host)
}

func (s *Service) SaveHostSelection(ctx context.Context, host RuleHost, version int64, catalog string, ids []string, actor, requestID string) (HostSelection, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return HostSelection{}, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return HostSelection{}, err
	}
	if ids == nil || len(ids) > engine.MaxRulesPerRun || version < 0 || catalog == "" {
		return HostSelection{}, ErrHostRules
	}
	current, err := readHostSelection(ctx, tx, host)
	if err != nil {
		return HostSelection{}, err
	}
	if version != current.RowVersion || catalog != current.Catalog {
		return HostSelection{}, ErrHostChanged
	}
	available := make(map[string]bool, len(current.Rules))
	for _, r := range current.Rules {
		available[r.ID] = true
	}
	for _, id := range ids {
		if !available[id] {
			return HostSelection{}, ErrHostRules
		}
		delete(available, id)
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	raw, err := json.Marshal(ids)
	if err != nil {
		return HostSelection{}, err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO host_rules(source_host,source,rule_ids,row_version) VALUES(?,?,?,1)
 ON CONFLICT(source_host,source) DO UPDATE SET rule_ids=excluded.rule_ids,row_version=row_version+1 WHERE row_version=?`, host.Host, host.Source, string(raw), version)
	if err != nil {
		return HostSelection{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return HostSelection{}, err
	}
	if n != 1 {
		return HostSelection{}, ErrHostChanged
	}
	change := map[string]any{"source": host.Source, "rule_ids": ids, "row_version": version + 1}
	if err := audit(ctx, tx, actor, "rule.host.update", "host", host.Host, requestID, change, "success"); err != nil {
		return HostSelection{}, err
	}
	updated, err := readHostSelection(ctx, tx, host)
	if err != nil {
		return HostSelection{}, err
	}
	return updated, tx.Commit()
}
