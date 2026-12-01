package analysis

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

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
	Revision  int64           `json:"draft_revision"`
	Spec      json.RawMessage `json:"spec"`
	UpdatedAt int64           `json:"updated_at_us"`
}

func ValidateCount(raw json.RawMessage) (RuleValidation, error) {
	compiled, err := compileCount(raw)
	return compiled.RuleValidation, err
}

func compileCount(raw json.RawMessage) (Draft, error) {
	compiled, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		return Draft{}, err
	}
	config := compiled.Config()
	if config.Type != "count" {
		return Draft{}, &predicate.Error{Code: "RULE_TYPE_UNSUPPORTED", Path: "/type", Message: "此版本的规则草稿仅支持 Count"}
	}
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

func (s *Service) Drafts(ctx context.Context, limit, offset int) (drafts []DraftSummary, err error) {
	rows, err := s.db.QueryContext(ctx, `SELECT rule_id,revision,updated_at FROM count_drafts ORDER BY updated_at DESC,rule_id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	drafts = []DraftSummary{}
	for rows.Next() {
		var d DraftSummary
		if err := rows.Scan(&d.RuleID, &d.Revision, &d.UpdatedAt); err != nil {
			return nil, err
		}
		drafts = append(drafts, d)
	}
	return drafts, rows.Err()
}

func (s *Service) Draft(ctx context.Context, id string) (Draft, error) {
	var draft Draft
	var raw string
	draft.RuleID, draft.SemanticsVersion = id, rule.SemanticsVersion
	err := s.db.QueryRowContext(ctx, `SELECT revision,spec_json,spec_hash,updated_at FROM count_drafts WHERE rule_id=?`, id).
		Scan(&draft.Revision, &raw, &draft.Hash, &draft.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	draft.Spec = json.RawMessage(raw)
	return draft, err
}

var ErrDraftVersion = errors.New("草稿已被更新，请重新载入版本后保留原编辑继续")

func (s *Service) SaveDraft(ctx context.Context, id string, revision int64, raw json.RawMessage, actor, requestID string) (Draft, error) {
	draft, err := compileCount(raw)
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
	var allowed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND role='admin' AND enabled=1)`, actor).Scan(&allowed); err != nil {
		return Draft{}, err
	}
	if !allowed {
		return Draft{}, ErrPermission
	}
	draft.UpdatedAt = time.Now().UnixMicro()
	var result sql.Result
	if revision == 0 {
		result, err = tx.ExecContext(ctx, `INSERT INTO count_drafts(rule_id,revision,spec_json,spec_hash,updated_at) VALUES(?,1,?,?,?) ON CONFLICT(rule_id) DO NOTHING`,
			id, string(draft.Spec), draft.Hash, draft.UpdatedAt)
	} else {
		result, err = tx.ExecContext(ctx, `UPDATE count_drafts SET revision=revision+1,spec_json=?,spec_hash=?,updated_at=? WHERE rule_id=? AND revision=?`,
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
	draft.Revision = revision + 1
	change, err := json.Marshal(map[string]any{"draft_revision": draft.Revision, "spec_hash": draft.Hash})
	if err != nil {
		return Draft{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
		VALUES(?,?,'rule.draft.save','rule',?,?,?,'success',?)`, rand.Text(), actor, id, requestID, string(change), draft.UpdatedAt); err != nil {
		return Draft{}, err
	}
	return draft, tx.Commit()
}
