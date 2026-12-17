package analysis

import (
	"bytes"
	"os"
	"testing"

	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

func TestSSHDefaults(t *testing.T) {
	s, _, store := setup(t)
	ctx := t.Context()
	install := func() {
		t.Helper()
		if err := s.InstallSSHDefaults(ctx); err != nil {
			t.Fatal(err)
		}
	}
	install()
	for _, id := range []string{"R-003", "R-004", "R-005"} {
		r, err := s.Published(ctx, id)
		if err != nil || !r.Enabled || r.Snapshot.Version != 1 {
			t.Fatal(id, err)
		}
		raw, err := os.ReadFile("../../../engine/testdata/rules/" + id + ".json")
		if err != nil {
			t.Fatal(err)
		}
		compiled, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
		if err != nil || compiled.Config().SpecHash != r.Snapshot.SpecHash {
			t.Fatal("默认规则与样例不一致", id, err)
		}
	}
	if _, err := s.SetRuleEnabled(ctx, "R-003", false, 1, "admin", "disable"); err != nil {
		t.Fatal(err)
	}
	install()
	if r, err := s.Published(ctx, "R-003"); err != nil || r.Enabled || count(t, store, "rule_versions") != 4 {
		t.Fatal("重复启动改变了已有规则", err)
	}
}

func TestSSHDefaultsPreserveDraft(t *testing.T) {
	s, _, store := setup(t)
	raw := bytes.Replace(builtinSpec, []byte("R-001"), []byte("R-004"), 1)
	if _, err := s.SaveDraft(t.Context(), "R-004", 0, raw, "admin", "draft"); err != nil {
		t.Fatal(err)
	}
	if err := s.InstallSSHDefaults(t.Context()); err != nil || count(t, store, "rule_versions") != 3 {
		t.Fatal("不应自动发布已有草稿的规则", err)
	}
}
