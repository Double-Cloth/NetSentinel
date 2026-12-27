package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
)

func TestWorkspaceBatchValidation(t *testing.T) {
	s, _, id := fixture(t, "A")
	ctx, w := t.Context(), analystWorkspace(s)
	const tool = "prepare_alert_batch"
	var many []string
	for i := 0; i <= maxBatchAlerts; i++ {
		many = append(many, fmt.Sprintf("a%d", i))
	}
	for _, raw := range []string{
		`{"ids":[],"action":"claim"}`, `{"ids":["a","a"],"action":"claim"}`,
		`{"ids":["a",null],"action":"claim"}`, `{"ids":["../a"],"action":"claim"}`,
		`{"ids":["a"],"action":"claim","reason":"多余"}`, `{"ids":["a"],"action":"claim","row_version":1}`,
		`{"ids":["a"],"action":"claim","status":"open"}`, `{"ids":["a"],"action":"claim","ids":["b"]}`,
		`{"ids":["a"],"action":"related"}`, `{"ids":["a"],"action":"comment"}`,
		`{"ids":["a"],"action":"close","reason":" "}`, encoded(object{"ids": many, "action": "claim"}),
	} {
		if _, err := w.Call(ctx, tool, []byte(raw)); err != ErrParameters {
			t.Errorf("未拒绝非法参数 %s: %v", raw, err)
		}
	}
	for _, raw := range []string{`{"limit":0}`, `{"limit":21}`, `{"limit":null}`, `{"ids":["a"]}`} {
		if _, err := w.Call(ctx, "list_alerts", []byte(raw)); err != ErrParameters {
			t.Error(raw, err)
		}
	}
	one, err := w.Call(ctx, "list_alerts", []byte(`{"limit":1,"status":"open"}`))
	must(t, err)
	if len(one.Items) != 1 || !one.More || !strings.Contains(one.Summary, "共 2 条") || !strings.Contains(one.Items[0].Label, "未分配") {
		t.Fatal(one)
	}
	for _, denied := range []string{"alerts.read", "alerts.act", "alerts.claim"} {
		other := w
		other.permissions = slices.DeleteFunc(slices.Clone(w.permissions), func(p string) bool { return p == denied })
		if _, err := other.Call(ctx, tool, []byte(`{}`)); err != ErrTool || strings.Contains(encoded(other.Skills()), "alert-batch") {
			t.Fatal("越权批量预览", denied, err)
		}
	}
	for _, ids := range [][]string{{"A1", "T2"}, {"A1", "A3"}, {"A1", id}} {
		_, err := w.resolve(references{"A1": {"alert", id}, "T2": {"task", "task"}}, function{tool, encoded(object{"ids": ids, "action": "claim"})})
		if err != ErrParameters {
			t.Error("未拒绝错误类型、猜测或真实编号", err)
		}
	}
	if _, err := w.Call(ctx, tool, []byte(encoded(object{"ids": []string{id, "missing"}, "action": "claim"}))); !errors.Is(err, analysis.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestWorkspaceBatchPreviewAndConfirmation(t *testing.T) {
	s, _, id := fixture(t, "A")
	ctx, w := t.Context(), analystWorkspace(s)
	allow := func() bool { return true }
	start, err := w.SavedChat(ctx, ChatInput{Skill: "alert-batch"}, ConversationRef{ID: "3f895cb4-790e-4e44-a795-6263ae59f090"}, "first", allow)
	must(t, err)
	if start.Batch == nil || len(start.Batch.Targets) != 2 || start.Proposal != nil || start.Batch.Action != "claim" {
		t.Fatal(start)
	}
	other := start.Batch.Targets[0].ID
	if other == id {
		other = start.Batch.Targets[1].ID
	}
	c, err := w.Conversation(ctx, start.Conversation.ID)
	must(t, err)
	if strings.Contains(encoded(c.Entries), `"batch":`) || strings.Contains(encoded(c.Entries), "row_version") || !strings.Contains(c.Entries[0].Answer, "曾生成操作预览") {
		t.Fatal("存档泄露待确认操作")
	}
	for _, target := range start.Batch.Targets {
		v, err := s.analysis.Alert(ctx, target.ID)
		must(t, err)
		if v.Status != "open" || v.RowVersion != target.Version {
			t.Fatal("预览写入了业务状态")
		}
	}
	// 另一人先认领一条。原预览不能覆盖该条，其他条目仍可独立确认和重试。
	claim := analysis.Disposition{Action: "claim", RowVersion: 1}
	_, err = s.analysis.ActOnAlert(ctx, "admin", "other", "admin-claim", other, claim)
	must(t, err)
	_, err = s.analysis.ActOnAlert(ctx, "analyst", "stale", "batch-key-0", other, claim)
	if !errors.Is(err, analysis.ErrAlertVersion) {
		t.Fatal(err)
	}
	fresh, err := w.SavedChat(ctx, ChatInput{Message: "认领这些告警"}, start.Conversation.ConversationRef, "again", allow)
	must(t, err)
	if fresh.Batch == nil || !slices.Equal(fresh.Batch.Targets, []AlertTarget{{id, 1}}) || !strings.Contains(encoded(fresh.Items), "已跳过") {
		t.Fatal(fresh)
	}
	first, err := s.analysis.ActOnAlert(ctx, "analyst", "submit", "batch-key-1", id, claim)
	must(t, err)
	retry, err := s.analysis.ActOnAlert(ctx, "analyst", "retry", "batch-key-1", id, claim)
	must(t, err)
	var count int
	must(t, s.db.QueryRow("SELECT count(*) FROM audit_logs WHERE action='alert.claim'").Scan(&count))
	if first.ID != retry.ID || count != 2 {
		t.Fatal(retry, count)
	}
	for _, action := range []string{"comment", "close", "false_positive"} {
		raw := encoded(object{"ids": []string{other, id}, "action": action, "reason": " 已人工复核 "})
		res, err := w.Call(ctx, "prepare_alert_batch", []byte(raw))
		must(t, err)
		if res.Items[0].ID != other || res.Batch == nil || !slices.Equal(res.Batch.Targets, []AlertTarget{{id, 2}}) || res.Batch.Reason != "已人工复核" {
			t.Fatal(res)
		}
	}
	empty, err := w.Chat(ctx, ChatInput{Message: "批量认领"}, nil)
	must(t, err)
	if empty.Batch != nil || len(empty.Items) != 0 {
		t.Fatal(empty)
	}
}

func TestWorkspaceModelBatch(t *testing.T) {
	s, _, id := fixture(t, "A")
	for _, separate := range []bool{false, true} {
		s.model = deepSeekClient(t, func(w http.ResponseWriter, r *http.Request) {
			var input struct{ Messages []message }
			if json.NewDecoder(r.Body).Decode(&input) != nil || strings.Contains(encoded(input.Messages), id) {
				t.Error("真实编号不能发送给模型")
			}
			calls := []call{{"list", "function", function{"list_alerts", `{"status":"open","limit":20}`}}}
			if len(input.Messages) > 2 {
				if !strings.Contains(input.Messages[3].Content, "A2") {
					t.Error("未能取得两个告警引用")
				}
				calls = []call{{"batch", "function", function{"prepare_alert_batch", `{"ids":["A2","A1"],"action":"claim"}`}}}
				if separate {
					calls = []call{{"first", "function", function{"prepare_alert", `{"id":"A2","action":"claim"}`}}, {"second", "function", function{"prepare_alert", `{"id":"A1","action":"claim"}`}}}
				}
			}
			json.NewEncoder(w).Encode(object{"choices": []object{{"message": message{Role: "assistant", Calls: calls}}}})
		})
		out, err := analystWorkspace(s).Chat(t.Context(), ChatInput{Message: "认领这两条待认领告警"}, func() bool { return true })
		must(t, err)
		if out.Batch == nil || len(out.Batch.Targets) != 2 || out.Batch.Targets[0].ID != out.Items[0].ID || !slices.Equal(out.Steps, []string{"list_alerts", "prepare_alert_batch"}) {
			t.Fatal(out)
		}
	}
}

func TestWorkspaceBatchReasonAndReferences(t *testing.T) {
	s, _, id := fixture(t, "A")
	w := analystWorkspace(s)
	ctx := t.Context()
	_, err := s.analysis.ActOnAlert(ctx, "analyst", "confirm", "reason-claim", id, analysis.Disposition{Action: "claim", RowVersion: 1})
	must(t, err)
	turn := chatTurn{refs: references{}, cache: map[function]string{}, ids: map[string]bool{}}
	allowed := func() bool { return true }
	// 尚未返回给模型的编号不可被同组后续调用使用。
	results, err := turn.observe(ctx, w, []call{
		{"list", "function", function{"list_alerts", `{"owner":"me"}`}},
		{"guess", "function", function{"get_alert", `{"id":"A1"}`}},
	}, "我负责的告警", allowed)
	must(t, err)
	if !strings.Contains(results[1].Content, ErrParameters.Error()) || len(turn.Steps) != 1 {
		t.Fatal(results)
	}
	fn := function{"prepare_alert_batch", `{"ids":["A1"],"action":"close","reason":"已复核"}`}
	results, err = turn.observe(ctx, w, []call{{"invent", "function", fn}}, "关闭这些", allowed)
	must(t, err)
	if turn.Batch != nil || !strings.Contains(results[0].Content, "共同理由") {
		t.Fatal("接受了代拟理由")
	}
	_, err = turn.observe(ctx, w, []call{{"valid", "function", fn}}, "关闭这些，理由是已复核", allowed)
	must(t, err)
	if turn.Batch == nil || turn.Batch.Reason != "已复核" || turn.Batch.Targets[0].Version != 2 {
		t.Fatal(turn.Batch)
	}
}
