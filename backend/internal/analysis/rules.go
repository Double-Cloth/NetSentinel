package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

type PublishedRule struct {
	RuleID              string        `json:"rule_id"`
	Name                string        `json:"name"`
	Source              string        `json:"source"`
	Type                string        `json:"type"`
	Snapshot            rule.Snapshot `json:"snapshot"`
	Enabled             bool          `json:"enabled"`
	RowVersion          int64         `json:"row_version"`
	PublishedBy         *string       `json:"published_by"`
	PublishedByUsername *string       `json:"published_by_username"`
	PublishedAt         int64         `json:"published_at_us"`
	DraftRevision       *int64        `json:"draft_revision"`
}

const publishedSelect = `SELECT v.rule_id,json_extract(v.spec_json,'$.name'),json_extract(v.spec_json,'$.source'),
	json_extract(v.spec_json,'$.type'),v.version,v.spec_json,v.spec_hash,v.engine_semantics_version,
	s.enabled,s.row_version,v.published_by,u.username,v.created_at,v.draft_revision
	FROM rule_versions v JOIN rule_states s ON s.rule_id=v.rule_id
	LEFT JOIN users u ON u.id=v.published_by`

func scanPublished(row scanner) (PublishedRule, error) {
	var p PublishedRule
	var raw string
	err := row.Scan(&p.RuleID, &p.Name, &p.Source, &p.Type, &p.Snapshot.Version, &raw, &p.Snapshot.SpecHash, &p.Snapshot.SemanticsVersion,
		&p.Enabled, &p.RowVersion, &p.PublishedBy, &p.PublishedByUsername, &p.PublishedAt, &p.DraftRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.Snapshot.Spec = json.RawMessage(raw)
	return p, err
}

type RuleFilter struct {
	Search, Severity string
	Deleted          bool
	Source           string
	Type             string
	Enabled          *bool
}

func (s *Service) Rules(ctx context.Context, filter RuleFilter) ([]PublishedRule, error) {
	conditions := []string{"v.version=s.latest_version", "s.deleted=?"}
	args := []any{filter.Deleted}
	if filter.Search != "" {
		conditions = append(conditions, "(instr(lower(v.rule_id),lower(?))>0 OR instr(lower(json_extract(v.spec_json,'$.name')),lower(?))>0)")
		args = append(args, filter.Search, filter.Search)
	}
	if filter.Severity != "" {
		conditions = append(conditions, "json_extract(v.spec_json,'$.severity')=?")
		args = append(args, filter.Severity)
	}
	if filter.Source != "" {
		conditions = append(conditions, "json_extract(v.spec_json,'$.source')=?")
		args = append(args, filter.Source)
	}
	if filter.Type != "" {
		conditions = append(conditions, "json_extract(v.spec_json,'$.type')=?")
		args = append(args, filter.Type)
	}
	if filter.Enabled != nil {
		conditions = append(conditions, "s.enabled=?")
		args = append(args, *filter.Enabled)
	}
	rows, err := s.db.QueryContext(ctx, publishedSelect+" WHERE "+strings.Join(conditions, " AND ")+" ORDER BY v.rule_id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PublishedRule{}
	for rows.Next() {
		p, err := scanPublished(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func latestRule(ctx context.Context, db ruleReader, id string) (PublishedRule, error) {
	return scanPublished(db.QueryRowContext(ctx, publishedSelect+" WHERE v.rule_id=? AND v.version=s.latest_version", id))
}

func (s *Service) Published(ctx context.Context, id string) (PublishedRule, error) {
	return latestRule(ctx, s.db, id)
}

type RuleDetail struct {
	*PublishedRule
	Draft *Draft `json:"draft,omitempty"`
}

// RuleWithDraft 在同一读取事务中返回编辑器所依据的发布状态与草稿修订。
func (s *Service) RuleWithDraft(ctx context.Context, id string) (RuleDetail, error) {
	var detail RuleDetail
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return detail, err
	}
	defer tx.Rollback()
	p, err := latestRule(ctx, tx, id)
	if err == nil {
		detail.PublishedRule = &p
	} else if !errors.Is(err, ErrNotFound) {
		return detail, err
	}
	d, err := readDraft(ctx, tx, id)
	if err == nil {
		detail.Draft = &d
	} else if !errors.Is(err, ErrNotFound) || detail.PublishedRule == nil {
		return detail, err
	}
	return detail, nil
}

func (s *Service) Version(ctx context.Context, id string, version int) (PublishedRule, error) {
	return scanPublished(s.db.QueryRowContext(ctx, publishedSelect+" WHERE v.rule_id=? AND v.version=?", id, version))
}

func (s *Service) Versions(ctx context.Context, id string, limit, offset int) (pagination.Page[PublishedRule], error) {
	page := pagination.New[PublishedRule](limit, offset)
	if !pagination.Valid(limit, offset) {
		return page, ErrInput
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM rule_states WHERE rule_id=?)`, id).Scan(&exists); err != nil {
		return page, err
	}
	if !exists {
		return page, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, publishedSelect+" WHERE v.rule_id=? ORDER BY v.version DESC LIMIT ? OFFSET ?", id, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		p, err := scanPublished(rows)
		if err != nil {
			return page, err
		}
		page.Items = append(page.Items, p)
	}
	return page, rows.Err()
}

var ErrRuleVersion = errors.New("规则版本已变化，或此草稿修订已经发布，请刷新后重试")
var ErrEnabledRuleLimit = fmt.Errorf("同一来源最多可启用 %d 条规则，请先停用此来源的其他规则再重试", engine.MaxRulesPerRun)

// 先排除本规则，更新当前版本不会额外占用一个名额。
func checkEnabledRuleCapacity(ctx context.Context, tx *sql.Tx, id, source string) error {
	var others int
	err := tx.QueryRowContext(ctx, `SELECT count(*) FROM rule_states s
		JOIN rule_versions v ON v.rule_id=s.rule_id AND v.version=s.latest_version
		WHERE s.enabled=1 AND s.rule_id<>? AND json_extract(v.spec_json,'$.source')=?`, id, source).Scan(&others)
	if err != nil {
		return err
	}
	if others >= engine.MaxRulesPerRun {
		return ErrEnabledRuleLimit
	}
	return nil
}

func (s *Service) Publish(ctx context.Context, id string, revision, rowVersion int64, actor, requestID string) (PublishedRule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PublishedRule{}, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return PublishedRule{}, err
	}
	draft, err := readDraft(ctx, tx, id)
	if err != nil {
		return PublishedRule{}, err
	}
	if draft.Revision != revision || draft.RowVersion != rowVersion {
		return PublishedRule{}, ErrRuleVersion
	}
	compiled, err := rule.Compile(rule.Snapshot{Spec: draft.Spec, SpecHash: draft.Hash, SemanticsVersion: draft.SemanticsVersion})
	if err != nil {
		return PublishedRule{}, err
	}
	var enabledOnPublish bool
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT enabled FROM rule_states WHERE rule_id=?),1)`, id).Scan(&enabledOnPublish); err != nil {
		return PublishedRule{}, err
	}
	if enabledOnPublish {
		if err := checkEnabledRuleCapacity(ctx, tx, id, compiled.Config().Source); err != nil {
			return PublishedRule{}, err
		}
	}
	// 发布行、最新版本、对象修订与审计在同一事务内生效。
	res, err := tx.ExecContext(ctx, `INSERT INTO rule_versions(rule_id,version,spec_json,spec_hash,engine_semantics_version,created_at,published_by,draft_revision)
		VALUES(?,COALESCE((SELECT latest_version FROM rule_states WHERE rule_id=?),0)+1,?,?,?,?,?,?)
		ON CONFLICT(rule_id,draft_revision) WHERE draft_revision IS NOT NULL DO NOTHING`, id, id, string(compiled.JSON()), draft.Hash, draft.SemanticsVersion, time.Now().UnixMicro(), actor, revision)
	if err != nil {
		return PublishedRule{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return PublishedRule{}, err
	}
	if n != 1 {
		return PublishedRule{}, ErrRuleVersion
	}
	p, err := latestRule(ctx, tx, id)
	if err != nil {
		return PublishedRule{}, err
	}
	change := map[string]any{"version": p.Snapshot.Version, "draft_revision": revision, "spec_hash": p.Snapshot.SpecHash, "row_version": p.RowVersion}
	if err := audit(ctx, tx, actor, "rule.publish", "rule", id, requestID, change, "success"); err != nil {
		return PublishedRule{}, err
	}
	return p, tx.Commit()
}

func (s *Service) SetRuleEnabled(ctx context.Context, id string, enabled bool, rowVersion int64, actor, requestID string) (PublishedRule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return PublishedRule{}, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return PublishedRule{}, err
	}
	p, err := latestRule(ctx, tx, id)
	if err != nil {
		return PublishedRule{}, err
	}
	if p.RowVersion != rowVersion {
		return PublishedRule{}, ErrRuleVersion
	}
	if p.Enabled != enabled {
		if enabled {
			if err := checkEnabledRuleCapacity(ctx, tx, id, p.Source); err != nil {
				return PublishedRule{}, err
			}
		}
		res, err := tx.ExecContext(ctx, `UPDATE rule_states SET enabled=?,deleted=0,row_version=row_version+1 WHERE rule_id=? AND row_version=?`, enabled, id, rowVersion)
		if err != nil {
			return PublishedRule{}, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return PublishedRule{}, err
		}
		if n != 1 {
			return PublishedRule{}, ErrRuleVersion
		}
		p.Enabled, p.RowVersion = enabled, p.RowVersion+1
	}
	change := map[string]any{"enabled": enabled, "row_version": p.RowVersion, "version": p.Snapshot.Version}
	if err := audit(ctx, tx, actor, "rule.enabled", "rule", id, requestID, change, "success"); err != nil {
		return PublishedRule{}, err
	}
	return p, tx.Commit()
}

// DeleteRule 不改写已发布版本或任务快照。重新启用已移出的规则仍需检查容量。
func (s *Service) DeleteRule(ctx context.Context, id string, version int64, draft bool, actor, requestID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = requireAdmin(ctx, tx, actor); err != nil {
		return err
	}
	query := `UPDATE rule_states SET deleted=1,enabled=0,row_version=row_version+1 WHERE rule_id=? AND row_version=? AND deleted=0`
	action := "rule.delete"
	key := "row_version"
	if draft {
		query = `UPDATE rule_drafts SET deleted=1 WHERE rule_id=? AND revision=? AND deleted=0`
		action = "rule.draft.delete"
		key = "draft_revision"
	}
	res, err := tx.ExecContext(ctx, query, id, version)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrRuleVersion
	}
	if err = audit(ctx, tx, actor, action, "rule", id, requestID, map[string]any{key: version}, "success"); err != nil {
		return err
	}
	return tx.Commit()
}
