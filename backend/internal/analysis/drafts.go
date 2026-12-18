package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/engine/predicate"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

type RuleValidation struct {
	RuleID           string `json:"rule_id"`
	Hash             string `json:"spec_hash"`
	SemanticsVersion string `json:"engine_semantics_version"`
}

type Draft struct {
	RuleValidation
	Revision   int64           `json:"draft_revision"`
	RowVersion int64           `json:"row_version"`
	Spec       json.RawMessage `json:"spec"`
	UpdatedAt  int64           `json:"updated_at_us"`
}

func ValidateRule(raw json.RawMessage) (RuleValidation, error) {
	compiled, err := compileDraft(raw)
	return compiled.RuleValidation, err
}

func compileDraft(raw json.RawMessage) (Draft, error) {
	compiled, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		return Draft{}, err
	}
	config := compiled.Config()
	return Draft{
		RuleValidation: RuleValidation{config.RuleID, config.SpecHash, rule.SemanticsVersion},
		Spec:           compiled.JSON(),
	}, nil
}

type DraftSummary struct {
	RuleID    string `json:"rule_id"`
	Revision  int64  `json:"draft_revision"`
	UpdatedAt int64  `json:"updated_at_us"`
}

func (s *Service) Drafts(ctx context.Context, limit, offset int, search string) (pagination.Page[DraftSummary], error) {
	page := pagination.New[DraftSummary](limit, offset)
	if !pagination.Valid(limit, offset) {
		return page, ErrInput
	}
	rows, err := s.db.QueryContext(ctx, `SELECT rule_id,revision,updated_at FROM rule_drafts WHERE deleted=0 AND instr(lower(rule_id),lower(?))>0 ORDER BY updated_at DESC,rule_id LIMIT ? OFFSET ?`, search, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		var d DraftSummary
		if err := rows.Scan(&d.RuleID, &d.Revision, &d.UpdatedAt); err != nil {
			return page, err
		}
		page.Items = append(page.Items, d)
	}
	return page, rows.Err()
}

func (s *Service) Draft(ctx context.Context, id string) (Draft, error) {
	return readDraft(ctx, s.db, id)
}

type ruleReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func readDraft(ctx context.Context, db ruleReader, id string) (Draft, error) {
	var draft Draft
	var raw string
	draft.RuleID, draft.SemanticsVersion = id, rule.SemanticsVersion
	err := db.QueryRowContext(ctx, `SELECT d.revision,d.spec_json,d.spec_hash,d.updated_at,COALESCE(s.row_version,0)
		FROM rule_drafts d LEFT JOIN rule_states s ON s.rule_id=d.rule_id WHERE d.rule_id=? AND d.deleted=0`, id).
		Scan(&draft.Revision, &raw, &draft.Hash, &draft.UpdatedAt, &draft.RowVersion)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	draft.Spec = json.RawMessage(raw)
	return draft, err
}

var ErrDraftVersion = errors.New("草稿已被更新，请重新载入版本后保留原编辑继续")

func (s *Service) SaveDraft(ctx context.Context, id string, revision int64, raw json.RawMessage, actor, requestID string) (Draft, error) {
	draft, err := compileDraft(raw)
	if err != nil {
		return draft, err
	}
	if id != draft.RuleID || revision < 0 {
		return Draft{}, &predicate.Error{Code: "RULE_SCHEMA_INVALID", Path: "/rule_id", Message: "URL 中的规则标识须与规则内容一致，且草稿修订不能为负"}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Draft{}, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return Draft{}, err
	}
	draft.UpdatedAt = time.Now().UnixMicro()
	var result sql.Result
	if revision == 0 {
		result, err = tx.ExecContext(ctx, `INSERT INTO rule_drafts(rule_id,revision,spec_json,spec_hash,updated_at) VALUES(?,1,?,?,?)
			ON CONFLICT(rule_id) DO UPDATE SET deleted=0,revision=rule_drafts.revision+1,spec_json=excluded.spec_json,
			spec_hash=excluded.spec_hash,updated_at=excluded.updated_at WHERE rule_drafts.deleted=1`,
			id, string(draft.Spec), draft.Hash, draft.UpdatedAt)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE rule_drafts SET revision=revision+1,spec_json=?,spec_hash=?,updated_at=? WHERE rule_id=? AND revision=? AND deleted=0`,
			string(draft.Spec), draft.Hash, draft.UpdatedAt, id, revision)
	}
	if err != nil {
		return Draft{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Draft{}, err
	}
	if n != 1 {
		return Draft{}, ErrDraftVersion
	}
	if err := tx.QueryRowContext(ctx, `SELECT revision,COALESCE(s.row_version,0) FROM rule_drafts d LEFT JOIN rule_states s ON s.rule_id=d.rule_id WHERE d.rule_id=?`, id).Scan(&draft.Revision, &draft.RowVersion); err != nil {
		return Draft{}, err
	}
	change := map[string]any{"draft_revision": draft.Revision, "spec_hash": draft.Hash}
	if err := audit(ctx, tx, actor, "rule.draft.save", "rule", id, requestID, change, "success"); err != nil {
		return Draft{}, err
	}
	return draft, tx.Commit()
}

func requireAdmin(ctx context.Context, tx *sql.Tx, actor string) error {
	var allowed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND role='admin' AND enabled=1)`, actor).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrPermission
	}
	return nil
}
