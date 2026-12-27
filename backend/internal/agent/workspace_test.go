package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func analystWorkspace(service *Service) Workspace {
	return service.Workspace(auth.Session{User: auth.User{ID: "analyst", Role: auth.Analyst},
		Permissions: []string{"alerts.read", "metrics.read", "tasks.read", "alerts.act", "alerts.claim", "tasks.rerun"}}, nil)
}

func TestWorkspaceTools(t *testing.T) {
	service, _, id := fixture(t, "A")
	ctx := t.Context()
	w := analystWorkspace(service)
	for _, p := range []string{`null`, `[]`, `{"status":null}`, `{"status":"invalid"}`, `{"offset":1001}`, `{"offset":0,"offset":1}`, `{"health":"failed"}`, `{"admin":true}`} {
		if _, err := w.Call(ctx, "list_alerts", []byte(p)); err != ErrParameters {
			t.Errorf("接受了无效筛选 %s", p)
		}
	}
	for _, p := range []string{`{"id":"a","action":"claim","reason":"unexpected"}`, `{"id":"a","action":"close"}`, `{"id":"a","action":"assign"}`, `{"id":"a","action":"comment","reason":"  "}`, `{"id":"a","action":"claim","row_version":1}`} {
		if _, err := w.Call(ctx, "prepare_alert", []byte(p)); err != ErrParameters {
			t.Errorf("接受了无效操作 %s", p)
		}
	}
	call := func(name string, args object) Observation {
		t.Helper()
		result, err := w.Call(ctx, name, []byte(encoded(args)))
		must(t, err)
		return result
	}
	if data := call("list_alerts", object{"severity": "medium"}); len(data.Items) != 1 || data.Items[0].ID != id {
		t.Fatal(data)
	}
	if data := call("workspace_summary", object{}); !strings.Contains(data.Summary, "2 条待处置") {
		t.Fatal(data)
	}
	tasks := call("list_tasks", object{"status": "succeeded"})
	if len(tasks.Items) != 1 {
		t.Fatal(tasks)
	}
	rerun := call("prepare_rerun", object{"id": tasks.Items[0].ID})
	if rerun.Proposal.Action != "rerun" || len(call("list_tasks", object{}).Items) != 1 {
		t.Fatal(rerun)
	}
	local, err := w.Chat(ctx, ChatInput{Skill: "alert-triage", Context: &Target{"alert", id}}, nil)
	must(t, err)
	if len(local.Items) != 1 || local.Items[0].ID != id || local.Steps[0] != "get_alert" {
		t.Fatal(local)
	}
	for _, bad := range []ChatInput{{}, {Skill: "unknown"}, {Skill: "task-review", Message: "x"}, {Message: "x", History: make([]Turn, 5)}, {Message: strings.Repeat("长", 1001)}, {Message: "x", Context: &Target{"alert", "../a"}}} {
		if _, err := w.Chat(ctx, bad, nil); err != ErrMessage {
			t.Fatalf("未拒绝无效对话 %+v", err)
		}
	}
	if _, err := w.Call(ctx, "prepare_alert", []byte(encoded(object{"id": id, "action": "comment", "reason": "越权"}))); err != ErrDenied {
		t.Fatal(err)
	}
	if _, err := w.Call(ctx, "prepare_alert", []byte(encoded(object{"id": id, "action": "related"}))); err != ErrDisabled {
		t.Fatal(err)
	}
	preview := call("prepare_alert", object{"id": id, "action": "claim"}).Proposal
	if preview.Version != 1 || preview.ID != id {
		t.Fatal(preview)
	}
	// 预览不写入。只有确认走原业务事务，重试复用同一记录。
	args := analysis.Disposition{Action: preview.Action, RowVersion: preview.Version}
	first, err := service.analysis.ActOnAlert(ctx, "analyst", "confirm", "agent-claim", id, args)
	must(t, err)
	repeated, err := service.analysis.ActOnAlert(ctx, "analyst", "retry", "agent-claim", id, args)
	must(t, err)
	if first.ID != repeated.ID {
		t.Fatal("重复认领")
	}
	for _, kind := range []string{"comment", "close", "false_positive"} {
		p := call("prepare_alert", object{"id": id, "action": kind, "reason": " 已复核 "}).Proposal
		if p.Version != 2 || p.Reason != "已复核" {
			t.Fatal(p)
		}
	}
	_, err = service.analysis.ActOnAlert(ctx, "analyst", "late", "late-claim", id, args)
	if !errors.Is(err, analysis.ErrAlertVersion) {
		t.Fatal(err)
	}
	var count int
	must(t, service.db.QueryRow("SELECT count(*) FROM audit_logs WHERE action LIKE 'alert.%' AND object_id=?", id).Scan(&count))
	if count != 1 {
		t.Fatal(count)
	}
}

func TestWorkspaceModelAndReferences(t *testing.T) {
	service, _, id := fixture(t, "A")
	var round atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		for _, secret := range []string{id, "lab-gateway", "192.0.2.42", "sshd", "synthetic-key", "session-value"} {
			if strings.Contains(string(raw), secret) {
				t.Error("模型请求包含非白名单内容")
			}
		}
		var input struct {
			Messages []message `json:"messages"`
			Choice   string    `json:"tool_choice"`
		}
		if json.Unmarshal(raw, &input) != nil || !slices.Contains([]string{"auto", "none"}, input.Choice) || !strings.Contains(input.Messages[0].Content, "name: alert-triage") {
			t.Error("未加载技能和工具")
		}
		c := call{Type: "function", ID: fmt.Sprint(round.Add(1))}
		switch c.ID {
		case "1":
			c.Function = function{"get_alert", `{"id":"A1"}`}
		case "2":
			last := input.Messages[len(input.Messages)-1]
			if last.CallID != "1" || !strings.Contains(last.Content, "R-001") || !strings.Contains(last.Content, "A1") {
				t.Error(last)
			}
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"请先核对告警。"}}]}`)
			return
		case "3":
			if len(input.Messages) != 4 || !strings.Contains(input.Messages[2].Content, "请先核对告警") {
				t.Error("未保留历史")
			}
			c.Function = function{"prepare_alert", `{"id":"A1","action":"claim"}`}
		default:
			c.Function = function{"prepare_alert", `{"id":"A2","action":"claim"}`}
		}
		json.NewEncoder(w).Encode(object{"choices": []object{{"message": message{Role: "assistant", Calls: []call{c}}}}})
	}))
	defer server.Close()
	service.model, service.unavailable = adapter(Config{true, server.URL, "offline", "synthetic-key"})
	w := analystWorkspace(service)
	allowed := func() bool { return true }
	target := Target{"alert", id}
	first, err := w.Chat(t.Context(), ChatInput{Message: "这条告警是什么", Context: &target}, allowed)
	must(t, err)
	if first.Answer != "请先核对告警。" || !slices.Equal(first.Steps, []string{"get_alert"}) || first.Items[0].ID != id {
		t.Fatal(first)
	}
	second, err := w.Chat(t.Context(), ChatInput{Message: "认领它", History: []Turn{{"这条告警是什么", first.Answer, []Target{target}}}}, allowed)
	must(t, err)
	if second.Proposal == nil || second.Proposal.ID != id || second.Proposal.Version != 1 {
		t.Fatal(second)
	}
	for _, name := range []string{"prepare_alert", "prepare_rerun"} {
		arg := `{"id":"A2","action":"claim"}`
		if name == "prepare_rerun" {
			arg = `{"id":"A1"}`
		}
		if _, err := w.resolve(references{"A1": target}, function{name, arg}); err != ErrParameters {
			t.Error("引用越界", err)
		}
	}
	var checks int
	if _, err := w.Chat(t.Context(), ChatInput{Message: "继续"}, func() bool { checks++; return checks == 1 }); err != ErrDenied {
		t.Error("未复核权限", err)
	}
	if out, err := w.Chat(t.Context(), ChatInput{Message: "继续"}, allowed); err != nil || round.Load() != 7 || out.Proposal != nil || !strings.Contains(out.Answer, "未生成操作预览") {
		t.Error("无效引用修正失败后应及时停止", out, err, round.Load())
	}
	actions, err := service.analysis.AlertActions(t.Context(), id, 10, 0)
	must(t, err)
	if len(actions.Items) != 0 {
		t.Fatal("对话绕过了确认")
	}
}
