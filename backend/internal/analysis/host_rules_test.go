package analysis

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
)

func TestHostRuleSelection(t *testing.T) {
	ctx := t.Context()
	s, datasets, store := setup(t)
	host := RuleHost{"server-node-01", "ssh"}
	first := importSSH(t, datasets, "ssh_r001_hit.log")
	before, err := s.HostSelection(ctx, host)
	if err != nil || len(before.Rules) != 1 || !before.Rules[0].Enabled || before.RowVersion != 0 {
		t.Fatal(before, err)
	}
	publishFixture(t, s, "R-003", 1)
	save := func(view HostSelection, ids []string, actor string) (HostSelection, error) {
		return s.SaveHostSelection(ctx, host, view.RowVersion, view.Catalog, ids, actor, "choice")
	}
	if _, err := save(before, []string{}, "admin"); !errors.Is(err, ErrHostChanged) {
		t.Fatal(err)
	}
	current, err := s.HostSelection(ctx, host)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := save(current, []string{}, "analyst"); !errors.Is(err, ErrPermission) {
		t.Fatal(err)
	}
	for _, ids := range [][]string{nil, {"R-001", "R-001"}, {"R-002"}} {
		if _, err := save(current, ids, "admin"); !errors.Is(err, ErrHostRules) {
			t.Fatal(ids, err)
		}
	}
	updated, err := save(current, []string{"R-003"}, "admin")
	if err != nil || updated.RowVersion != 1 || updated.Rules[0].Enabled || !updated.Rules[1].Enabled {
		t.Fatal(updated, err)
	}
	if _, err := save(current, []string{}, "admin"); !errors.Is(err, ErrHostChanged) {
		t.Fatal(err)
	}
	review, err := s.Create(ctx, "analyst", "review", "host-review", first.ID, "")
	if err != nil || len(review.Snapshot.selectedRules()) != 1 || !bytes.Contains(review.Snapshot.Rule.Spec, []byte("R-003")) {
		t.Fatal(review, err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	auto := func(host string, n int, want int) {
		input := dataset.Input{SourceHost: host, Format: "ssh_rfc3339"}
		data := bytes.ReplaceAll(raw, []byte("server-node-01"), []byte(host))
		result, err := datasets.Import(ctx, input, append(data, bytes.Repeat([]byte("\n"), n)...), "admin", "host-auto")
		if err != nil {
			t.Fatal(err)
		}
		page, err := s.Tasks(ctx, Filter{DatasetID: result.Dataset.ID, Limit: 10})
		if err != nil || (want == 0 && len(page.Items) != 0) || (want > 0 && (len(page.Items) != 1 || len(page.Items[0].Snapshot.selectedRules()) != want)) {
			t.Fatal(host, page, err)
		}
		if want == 1 && !bytes.Contains(page.Items[0].Snapshot.Rule.Spec, []byte("R-003")) {
			t.Fatal("自动分析选择了其他规则")
		}
	}
	auto(host.Host, 1, 1)
	auto("server-node-02", 1, 2)
	if _, err := save(updated, []string{}, "admin"); err != nil {
		t.Fatal(err)
	}
	auto(host.Host, 2, 0)
	if _, err := s.Create(ctx, "analyst", "empty", "host-empty", first.ID, ""); !errors.Is(err, ErrNoMatchingRules) {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "analyst", "explicit", "host-explicit", first.ID, "", RuleRef{"R-001", 1}); err != nil {
		t.Fatal(err)
	}
	old, err := s.Task(ctx, review.ID)
	if err != nil || old.SnapshotHash != review.SnapshotHash {
		t.Fatal("已排队任务变化", err)
	}
	var audits int
	if err := store.DB.QueryRow("SELECT count(*) FROM audit_logs WHERE action='rule.host.update'").Scan(&audits); err != nil || audits != 2 {
		t.Fatal(audits, err)
	}
}
