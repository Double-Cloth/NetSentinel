package analysis

import (
	"context"
	"crypto/rand"
	"embed"
	"errors"
	"time"

	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

//go:embed r003.json r004.json r005.json
var sshDefaults embed.FS

// InstallSSHDefaults 补齐可选规则，保留用户草稿、发布历史与启停选择。
func (s *Service) InstallSSHDefaults(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	files, err := sshDefaults.ReadDir(".")
	if err != nil {
		return err
	}
	for _, file := range files {
		raw, err := sshDefaults.ReadFile(file.Name())
		if err != nil {
			return err
		}
		compiled, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
		if err != nil {
			return err
		}
		cfg := compiled.Config()
		if err := checkEnabledRuleCapacity(ctx, tx, cfg.RuleID, cfg.Source); err != nil {
			if errors.Is(err, ErrEnabledRuleLimit) {
				continue
			}
			return err
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO rule_versions(rule_id,version,spec_json,spec_hash,engine_semantics_version,created_at)
			SELECT ?,1,?,?,?,? WHERE NOT EXISTS (SELECT 1 FROM rule_drafts WHERE rule_id=?)
			ON CONFLICT(rule_id,version) DO NOTHING`, cfg.RuleID, string(compiled.JSON()), cfg.SpecHash, rule.SemanticsVersion, time.Now().UnixMicro(), cfg.RuleID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 1 {
			if err := audit(ctx, tx, "", "rules.install", "rule", cfg.RuleID, rand.Text(), map[string]any{"version": 1, "spec_hash": cfg.SpecHash}, "success"); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
