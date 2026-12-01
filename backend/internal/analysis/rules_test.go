package analysis

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
	"github.com/Double-Cloth/NetSentinel/backend/migrations"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

func TestRulePublishingConflictsAndAtomicAudit(t *testing.T) {
	s, _, store := setup(t)
	ctx := context.Background()
	for _, id := range []string{"R-002", "R-003"} {
		raw, err := os.ReadFile("../../../engine/testdata/rules/" + id + ".json")
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.SaveDraft(ctx, id, 0, raw, "admin", "draft")
		if err != nil || d.RowVersion != 0 {
			t.Fatal(d, err)
		}
		if _, err := s.Publish(ctx, id, 1, 0, "analyst", "denied"); !errors.Is(err, ErrPermission) {
			t.Fatal(err)
		}
		out := make(chan error, 2)
		for range 2 {
			go func() { _, err := s.Publish(ctx, id, 1, 0, "admin", "publish"); out <- err }()
		}
		first, second := <-out, <-out
		if !((first == nil && errors.Is(second, ErrRuleVersion)) || (second == nil && errors.Is(first, ErrRuleVersion))) {
			t.Fatal("并发发布同一修订应恰好成功一次", first, second)
		}
		_, err = s.SetRuleEnabled(ctx, id, false, 1, "admin", "disable")
		if err != nil {
			t.Fatal(err)
		}
		d, err = s.SaveDraft(ctx, id, 1, raw, "admin", "draft-again")
		if err != nil || d.RowVersion != 2 || d.Revision != 2 {
			t.Fatal(d, err)
		}
		_, err = s.Publish(ctx, id, 1, 2, "admin", "old-draft")
		if !errors.Is(err, ErrRuleVersion) {
			t.Fatal("发布了旧草稿", err)
		}
		p, err := s.Publish(ctx, id, 2, 2, "admin", "publish-second")
		if err != nil || p.Enabled || p.RowVersion != 3 || p.Snapshot.Version != 2 {
			t.Fatal(p, err)
		}
		_, err = s.Publish(ctx, id, 2, 3, "admin", "same-revision")
		if !errors.Is(err, ErrRuleVersion) {
			t.Fatal("已发布修订获得了新版本", err)
		}
		page, err := s.Versions(ctx, id, 1, 0)
		if err != nil || len(page.Items) != 1 || page.Items[0].Snapshot.Version != 2 || !page.HasMore {
			t.Fatal(page, err)
		}
		old, err := s.Version(ctx, id, 1)
		if err != nil || !bytes.Equal(old.Snapshot.Spec, d.Spec) || old.PublishedBy == nil || *old.PublishedBy != "admin" || old.DraftRevision == nil || *old.DraftRevision != 1 {
			t.Fatal(old, err)
		}
	}
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_rule_audit BEFORE INSERT ON audit_logs WHEN NEW.action IN ('rule.publish','rule.enabled') BEGIN SELECT RAISE(ABORT,'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	_, err := s.SaveDraft(ctx, "R-001", 0, builtinSpec, "admin", "draft")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, "R-001", 1, 1, "admin", "rolled-back-publish"); err == nil {
		t.Fatal("审计失败仍发布了版本")
	}
	if _, err := s.SetRuleEnabled(ctx, "R-001", false, 1, "admin", "rolled-back-disable"); err == nil {
		t.Fatal("审计失败仍停用了规则")
	}
	p, err := s.Published(ctx, "R-001")
	if err != nil || !p.Enabled || p.RowVersion != 1 || p.Snapshot.Version != 1 {
		t.Fatal("失败事务改变了发布状态", p, err)
	}
}

func TestEnabledRuleCapacityProtectsPublicationAndCollection(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	input := importSSH(t, datasets, "ssh_r001_hit.log")
	for i := 1; i < engine.MaxRulesPerRun; i++ {
		id := fmt.Sprintf("SSH-%03d", i)
		raw := bytes.Replace(builtinSpec, []byte("R-001"), []byte(id), 1)
		if _, err := s.SaveDraft(ctx, id, 0, raw, "admin", "draft"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Publish(ctx, id, 1, 0, "admin", "publish"); err != nil {
			t.Fatalf("到达上限前发布 %s 失败：%v", id, err)
		}
	}
	// 满额时可更新同来源已启用规则，也可在独立来源发布。
	if _, err := s.SaveDraft(ctx, "R-001", 0, builtinSpec, "admin", "edit"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Publish(ctx, "R-001", 1, 1, "admin", "update"); err != nil {
		t.Fatal(err)
	}
	nginx := publishFixture(t, s, "R-002", 1)
	extra := bytes.Replace(builtinSpec, []byte("R-001"), []byte("EXTRA"), 1)
	if _, err := s.SaveDraft(ctx, "EXTRA", 0, extra, "admin", "extra"); err != nil {
		t.Fatal(err)
	}
	changeSource := bytes.Replace(builtinSpec, []byte("R-001"), []byte("R-002"), 1)
	if _, err := s.SaveDraft(ctx, "R-002", 1, changeSource, "admin", "change-source"); err != nil {
		t.Fatal(err)
	}

	versions, audits := count(t, store, "rule_versions"), count(t, store, "audit_logs")
	if _, err := s.Publish(ctx, "EXTRA", 1, 0, "admin", "full"); !errors.Is(err, ErrEnabledRuleLimit) {
		t.Fatal("首次发布未拒绝超限", err)
	}
	if _, err := s.Publish(ctx, "R-002", 2, nginx.RowVersion, "admin", "full-source"); !errors.Is(err, ErrEnabledRuleLimit) {
		t.Fatal("改来源未拒绝超限", err)
	}
	if _, err := s.Published(ctx, "EXTRA"); !errors.Is(err, ErrNotFound) {
		t.Fatal("超限产生了半成品规则", err)
	}
	unchanged, err := s.Published(ctx, "R-002")
	if err != nil || unchanged.Source != "nginx" || unchanged.RowVersion != nginx.RowVersion || unchanged.Snapshot.SpecHash != nginx.Snapshot.SpecHash ||
		count(t, store, "rule_versions") != versions || count(t, store, "audit_logs") != audits {
		t.Fatal("拒绝发布后历史、审计或原规则变化", unchanged, err)
	}

	disabled, err := s.SetRuleEnabled(ctx, "R-002", false, nginx.RowVersion, "admin", "disable")
	if err != nil {
		t.Fatal(err)
	}
	moved, err := s.Publish(ctx, "R-002", 2, disabled.RowVersion, "admin", "publish-disabled")
	if err != nil || moved.Enabled || moved.Source != "ssh" {
		t.Fatal("停用规则更换来源不应占用名额", moved, err)
	}
	audits = count(t, store, "audit_logs")
	if _, err := s.SetRuleEnabled(ctx, "R-002", true, moved.RowVersion, "admin", "full-enable"); !errors.Is(err, ErrEnabledRuleLimit) {
		t.Fatal("启用未拒绝超限", err)
	}
	unchanged, err = s.Published(ctx, "R-002")
	if err != nil || unchanged.Enabled || unchanged.RowVersion != moved.RowVersion || count(t, store, "audit_logs") != audits {
		t.Fatal("拒绝启用出现半更新", unchanged, err)
	}

	// 既有输入在满额时仍可排队，规则集完整；释放一个名额即可重试启用。
	task, err := s.Create(ctx, "analyst", "full-default", "full-default-key", input.ID, "")
	if err != nil || len(task.Snapshot.selectedRules()) != engine.MaxRulesPerRun {
		t.Fatal("满额规则集无法创建任务", err)
	}
	newInput := importSSH(t, datasets, "ssh_r001_no_hit.log")
	auto, err := s.Tasks(ctx, Filter{DatasetID: newInput.ID, Limit: 1})
	if err != nil || len(auto.Items) != 1 || auto.Items[0].Origin != "automatic" || len(auto.Items[0].Snapshot.selectedRules()) != engine.MaxRulesPerRun {
		t.Fatal("拒绝超限后新输入无法自动排队", err)
	}
	if _, err := s.SetRuleEnabled(ctx, "SSH-001", false, 1, "admin", "free"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetRuleEnabled(ctx, "R-002", true, moved.RowVersion, "admin", "retry"); err != nil {
		t.Fatal("释放名额后重试失败", err)
	}
}

func TestRuleLifecycleUpgradeKeepsBuiltinAndLegacyDraft(t *testing.T) {
	ctx := context.Background()
	store, err := repository.Open(ctx, filepath.Join(t.TempDir(), "v01.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.DB.Exec(`CREATE TABLE schema_migrations(name TEXT PRIMARY KEY, checksum TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0001_identity.sql", "0002_datasets.sql", "0003_analysis.sql", "0004_collection.sql"} {
		raw, err := migrations.Files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.DB.Exec(string(raw)); err != nil {
			t.Fatal(err)
		}
		if _, err := store.DB.Exec(`INSERT INTO schema_migrations VALUES(?,?,1)`, name, hash(raw)); err != nil {
			t.Fatal(err)
		}
	}
	compiled, err := rule.Compile(rule.Snapshot{Spec: builtinSpec, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	spec, digest := string(compiled.JSON()), compiled.Config().SpecHash
	if _, err := store.DB.Exec(`INSERT INTO rule_versions VALUES('R-001',1,?,?,?,123)`, spec, digest, rule.SemanticsVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO count_drafts VALUES('R-001',9,?,?,456)`, spec, digest); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Version(ctx, "R-001", 1)
	if err != nil || !p.Enabled || p.RowVersion != 1 || p.PublishedBy != nil || p.PublishedByUsername != nil || p.DraftRevision != nil || p.PublishedAt != 123 || p.Snapshot.SpecHash != digest || string(p.Snapshot.Spec) != spec {
		t.Fatal(p, err)
	}
	d, err := s.Draft(ctx, "R-001")
	if err != nil || d.RowVersion != 1 || d.Revision != 9 || d.UpdatedAt != 456 || d.Hash != digest || string(d.Spec) != spec {
		t.Fatal(d, err)
	}
}
