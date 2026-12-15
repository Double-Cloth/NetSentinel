package analysis

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

func publishFixture(t *testing.T, service *Service, id string, version int) PublishedRule {
	t.Helper()
	raw, err := os.ReadFile("../../../engine/testdata/rules/" + id + ".json")
	if err != nil {
		t.Fatal(err)
	}
	draft, err := service.SaveDraft(t.Context(), id, 0, raw, "admin", "save-rule")
	if err != nil {
		t.Fatal(err)
	}
	published, err := service.Publish(t.Context(), id, draft.Revision, draft.RowVersion, "admin", "publish-rule")
	if err != nil || published.Snapshot.Version != version {
		t.Fatal(published, err)
	}
	return published
}

func TestQueuedRuleSetSurvivesPublicationAndDisable(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	sequence := publishFixture(t, s, "R-003", 1)
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("2026-11-26T10:05:00+08:00 server-node-01 sshd[21006]: Accepted password for root from 192.0.2.10 port 49106 ssh2\n")...)
	input := dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}
	imported, err := datasets.Import(ctx, input, raw, "admin", "automatic")
	if err != nil {
		t.Fatal(err)
	}
	datasetID := imported.Dataset.ID
	page, err := s.Tasks(ctx, Filter{Limit: 10, DatasetID: datasetID})
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Snapshot.Rules) != 2 {
		t.Fatal(page, err)
	}
	original := page.Items[0]
	if _, err := datasets.Import(ctx, input, raw, "admin", "automatic-retry"); err != nil || count(t, store, "analysis_tasks") != 1 {
		t.Fatal("重复补录产生了额外多规则任务", err)
	}
	publishFixture(t, s, "R-001", 2)
	if _, err := s.SetRuleEnabled(ctx, "R-003", false, sequence.RowVersion, "admin", "disable"); err != nil {
		t.Fatal(err)
	}
	newTask, err := s.Create(ctx, "analyst", "new", "selection-new", datasetID, "")
	if err != nil || newTask.Snapshot.Rule.Version != 2 || len(newTask.Snapshot.Rules) != 0 {
		t.Fatal("新建任务未选择当前的启用版本", newTask, err)
	}
	for range 2 {
		if worked, err := s.processNext(ctx); !worked || err != nil {
			t.Fatal(worked, err)
		}
	}
	items, err := s.Alerts(ctx, Filter{Limit: 20, TaskID: original.ID})
	if err != nil || len(items.Items) != 2 {
		t.Fatal(items, err)
	}
	found := map[string]int{}
	for _, item := range items.Items {
		if item.Finding.RuleVersion != 1 {
			t.Fatal("已排队任务使用了后来发布的版本", item)
		}
		found[item.Finding.RuleID] = len(item.Finding.Evidence)
	}
	if found["R-001"] != 5 || found["R-003"] != 6 {
		t.Fatal("Count 或 Sequence 未保留完整证据", found)
	}
	t.Run("组合筛选分页统计正式告警而非证据行", func(t *testing.T) {
		filter := Filter{TaskID: original.ID, DatasetID: datasetID, Status: "active", IP: "192.0.2.10", Limit: 1}
		for offset, want := range []string{"R-003", "R-001"} {
			filter.Offset = offset
			part, err := s.Alerts(ctx, filter)
			if err != nil || part.Total != 2 || part.HasMore != (offset == 0) || len(part.Items) != 1 || part.Items[0].Finding.RuleID != want {
				t.Fatal(offset, part, err)
			}
		}
		filter.Offset, filter.Severity, filter.RuleID = 0, "high", "R-001"
		empty, err := s.Alerts(ctx, filter)
		if err != nil || empty.Total != 0 || empty.HasMore || len(empty.Items) != 0 {
			t.Fatal(empty, err)
		}
	})
	items, err = s.Alerts(ctx, Filter{Limit: 20, TaskID: newTask.ID})
	if err != nil || len(items.Items) != 1 || items.Items[0].Finding.RuleVersion != 2 {
		t.Fatal(items, err)
	}
	rerun, err := s.Create(ctx, "analyst", "rerun", "selection-rerun", "", original.ID)
	if err != nil || rerun.SnapshotHash != original.SnapshotHash {
		t.Fatal("重跑未复制原始多规则快照", rerun, err)
	}
	if _, err := s.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	rerun, err = s.Task(ctx, rerun.ID)
	if err != nil || rerun.ReusedAlerts != 2 || rerun.NewAlerts != 0 {
		t.Fatal(rerun, err)
	}
	refs := []RuleRef{{"R-003", 1}, {"R-001", 1}}
	explicit, err := s.Create(ctx, "analyst", "pinned", "selection-pinned", datasetID, "", refs...)
	if err != nil || explicit.SnapshotHash != original.SnapshotHash {
		t.Fatal("显式复核旧版本失败", explicit, err)
	}
	again, err := s.Create(ctx, "analyst", "again", "selection-pinned", datasetID, "", refs[1], refs[0])
	if err != nil || again.ID != explicit.ID {
		t.Fatal("同组规则调整顺序未复用幂等请求", again, err)
	}
	if _, err := s.Create(ctx, "analyst", "conflict", "selection-pinned", datasetID, "", RuleRef{"R-001", 2}); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for _, invalid := range [][]RuleRef{{}, {{"R-001", 1}, {"R-001", 2}}, {{"R-001", 7}}} {
		if _, err := s.Create(ctx, "analyst", "invalid", "selection-invalid", datasetID, "", invalid...); !errors.Is(err, ErrInput) {
			t.Fatal(invalid, err)
		}
	}
}

func TestCompatibleNginxDefaultsAndEmptySelection(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	input := dataset.Input{Format: "nginx_combined", SourceHost: "nginx"}
	var logs strings.Builder
	for i := range 20 {
		fmt.Fprintf(&logs, "192.0.2.70 - - [26/Nov/2026:16:00:%02d +0800] \"GET /path%d HTTP/1.1\" 404 1 \"-\" \"synthetic\"\n", i, i)
	}
	raw := []byte(logs.String())
	result, err := datasets.Import(ctx, input, raw, "admin", "no-compatible-rule")
	if err != nil || result.Dataset.Status != "ready" || count(t, store, "analysis_tasks") != 0 {
		t.Fatal(result, err)
	}
	if _, err := s.Create(ctx, "analyst", "manual", "nginx-empty", result.Dataset.ID, ""); !errors.Is(err, ErrNoMatchingRules) {
		t.Fatal(err)
	}
	distinct := publishFixture(t, s, "R-002", 1)
	if _, err := datasets.Import(ctx, input, raw, "admin", "automatic"); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	found, err := s.Alerts(ctx, Filter{Limit: 10, DatasetID: result.Dataset.ID})
	if err != nil || len(found.Items) != 1 || found.Items[0].Finding.RuleID != "R-002" || len(found.Items[0].Finding.Evidence) != 20 {
		t.Fatal(found, err)
	}
	if _, err := s.Create(ctx, "analyst", "wrong", "nginx-wrong", result.Dataset.ID, "", RuleRef{"R-001", 1}); !errors.Is(err, ErrInput) {
		t.Fatal(err)
	}
	if _, err := s.SetRuleEnabled(ctx, "R-002", false, distinct.RowVersion, "admin", "disable"); err != nil {
		t.Fatal(err)
	}
	if _, err := datasets.Import(ctx, input, raw, "admin", "disabled"); err != nil || count(t, store, "analysis_tasks") != 1 {
		t.Fatal(err)
	}
	page, err := s.Tasks(ctx, Filter{Limit: 10, DatasetID: result.Dataset.ID})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	var stats struct {
		Rules map[string]json.RawMessage `json:"rules"`
	}
	if err := json.Unmarshal(page.Items[0].Stats, &stats); err != nil || len(stats.Rules) != 1 || stats.Rules["R-002"] == nil {
		t.Fatal("来源筛选未生效", stats, err)
	}
}

func TestDefaultRuleLimitRollsBackInput(t *testing.T) {
	_, datasets, store := setup(t)
	ctx := t.Context()
	// 绕过管理接口写入超限配置，验证任务侧仍拒绝截断规则集并回滚输入。
	tx, err := store.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for i := range engine.MaxRulesPerRun {
		id := fmt.Sprintf("SYN-%03d", i)
		spec := bytes.Replace(builtinSpec, []byte("R-001"), []byte(id), 1)
		compiled, err := rule.Compile(rule.Snapshot{Spec: spec, SemanticsVersion: rule.SemanticsVersion})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO rule_versions(rule_id,version,spec_json,spec_hash,engine_semantics_version,created_at)
			VALUES(?,1,?,?,?,0)`, id, string(compiled.JSON()), compiled.Config().SpecHash, rule.SemanticsVersion); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	_, err = datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, raw, "admin", "too-many-rules")
	if !errors.Is(err, ErrRuleLimit) || count(t, store, "datasets") != 0 || count(t, store, "analysis_tasks") != 0 {
		t.Fatal("规则超限应完整回滚，不能截断选择", err)
	}
}
