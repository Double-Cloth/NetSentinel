package agent

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
)

func TestConversationOwnershipAndPurge(t *testing.T) {
	s, d, id := fixture(t, "A")
	ctx := t.Context()
	w := analystWorkspace(s)
	allowed := func() bool { return true }
	ref := ConversationRef{ID: "3f895cb4-790e-4e44-a795-6263ae59f090"}
	first, err := w.SavedChat(ctx, ChatInput{Skill: "alert-triage"}, ref, "start", allowed)
	must(t, err)
	ref = first.Conversation.ConversationRef
	preview, err := w.SavedChat(ctx, ChatInput{Message: "认领当前告警", Context: &Target{"alert", id}}, ref, "preview", allowed)
	must(t, err)
	if preview.Proposal == nil {
		t.Fatal("遗漏实时预览")
	}
	c, err := w.Conversation(ctx, ref.ID)
	must(t, err)
	if len(c.Entries) != 2 || strings.Contains(encoded(c), "proposal") || c.history()[1].Targets[0].ID != id {
		t.Fatal("历史未隔离操作或丢失引用")
	}
	// 同角色其他账号、同账号不同角色都不能访问。
	_, err = s.db.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('other','other','unused','analyst',0)`)
	must(t, err)
	for _, user := range []auth.User{{ID: "other", Role: auth.Analyst}, {ID: "analyst", Role: auth.Auditor}} {
		other := w
		other.user = user
		if _, err := other.Conversation(ctx, c.ID); err != sql.ErrNoRows {
			t.Fatal(err)
		}
		if err := other.DeleteConversation(ctx, c.ConversationRef, "other"); err != ErrConversation {
			t.Fatal(err)
		}
	}
	_, err = s.db.Exec(`UPDATE users SET role='auditor' WHERE id='analyst'`)
	must(t, err)
	if _, err := w.Conversation(ctx, c.ID); err != sql.ErrNoRows {
		t.Fatal("角色变化后仍读取到旧历史")
	}
	if err := w.DeleteConversation(ctx, c.ConversationRef, "stale"); err != ErrDenied {
		t.Fatal(err)
	}
	_, err = s.db.Exec(`UPDATE users SET role='analyst' WHERE id='analyst'`)
	must(t, err)
	scope, err := d.PreviewPurge(ctx, "admin")
	must(t, err)
	if scope.Conversations != 1 {
		t.Fatal(scope)
	}
	ref = c.ConversationRef
	for range 30 {
		next, err := w.SavedChat(ctx, ChatInput{Skill: "task-review"}, ref, "follow", allowed)
		must(t, err)
		ref = next.Conversation.ConversationRef
	}
	c, err = w.Conversation(ctx, ref.ID)
	must(t, err)
	if len(c.Entries) != 30 || len(c.history()) != 4 || c.Title != "告警研判" || c.Version != 32 {
		t.Fatal("轮数、版本或标题有误")
	}
	if _, err := d.Purge(ctx, scope.Revision, "admin", "changed"); !errors.Is(err, dataset.ErrPurgeChanged) {
		t.Fatal(err)
	}
	var audits int
	must(t, s.db.QueryRow(`SELECT count(*) FROM audit_logs WHERE object_type='conversation' AND change_json='{}'`).Scan(&audits))
	if audits != 32 {
		t.Fatal(audits)
	}
	// 写审计失败时删除也回滚。
	_, err = s.db.Exec(`CREATE TRIGGER reject_delete BEFORE INSERT ON audit_logs WHEN NEW.action='conversation.delete' BEGIN SELECT RAISE(ABORT,'故障注入'); END`)
	must(t, err)
	if err := w.DeleteConversation(ctx, ref, "delete"); err == nil {
		t.Fatal("未回滚")
	}
	_, err = w.Conversation(ctx, c.ID)
	must(t, err)
	// 模拟首次问答已查出结果，全量清除恰好在保存前完成。
	_, err = w.SavedChat(ctx, ChatInput{Skill: "shift-briefing"}, ConversationRef{ID: "afa8dacc-aa9a-40f9-981b-19faef44bc73"}, "racing", func() bool {
		scope, err := d.PreviewPurge(ctx, "admin")
		must(t, err)
		_, err = d.Purge(ctx, scope.Revision, "admin", "purge")
		must(t, err)
		return true
	})
	if err != ErrConversation {
		t.Fatal(err)
	}
	page, err := w.Conversations(ctx, 10, 0)
	must(t, err)
	if len(page.Items) != 0 {
		t.Fatal("清除后旧数据被写回")
	}
}

func TestSavedChatModelIsolation(t *testing.T) {
	s, _, _ := fixture(t, "A")
	w := analystWorkspace(s)
	ctx := t.Context()
	allowed := func() bool { return true }
	first := ConversationRef{ID: "441a696a-0d74-407a-a71b-73adfbc9bca1"}
	second := ConversationRef{ID: "3f895cb4-790e-4e44-a795-6263ae59f090"}
	start, err := w.SavedChat(ctx, ChatInput{Message: "高危告警"}, first, "first", allowed)
	must(t, err)
	_, err = w.SavedChat(ctx, ChatInput{Message: "失败任务"}, second, "second", allowed)
	must(t, err)
	s.model = deepSeekClient(t, func(writer http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		// 技能说明本身也会提到失败任务，只匹配独立的历史消息。
		if !strings.Contains(string(body), `"content":"高危告警"`) || strings.Contains(string(body), `"content":"失败任务"`) ||
			strings.Contains(string(body), first.ID) || strings.Contains(string(body), start.Items[0].ID) {
			t.Error("其他对话或真实编号进入模型请求")
		}
		io.WriteString(writer, `{"choices":[{"message":{"role":"assistant","content":"请核对详情。"}}]}`)
	})
	next, err := w.SavedChat(ctx, ChatInput{Message: "继续排查"}, start.Conversation.ConversationRef, "follow", allowed)
	must(t, err)
	page, err := w.Conversations(ctx, 1, 0)
	must(t, err)
	if !page.HasMore || page.Items[0].ID != first.ID || next.Conversation.Version != 2 {
		t.Fatal(page)
	}
	_, err = w.SavedChat(ctx, ChatInput{Skill: "shift-briefing"}, next.Conversation.ConversationRef, "denied", func() bool { return false })
	if err != ErrDenied {
		t.Fatal(err)
	}
	stored, err := w.Conversation(ctx, first.ID)
	must(t, err)
	if stored.Version != 2 {
		t.Fatal("会话失效后仍然写入")
	}
}

func TestWorkspaceContextTools(t *testing.T) {
	s, d, id := fixture(t, "A")
	ctx := t.Context()
	w := analystWorkspace(s)
	_, err := s.analysis.ActOnAlert(ctx, "analyst", "confirm", "agent-claim", id, analysis.Disposition{Action: "claim", RowVersion: 1})
	must(t, err)
	_, err = s.analysis.ActOnAlert(ctx, "analyst", "comment", "agent-comment", id, analysis.Disposition{Action: "comment", RowVersion: 2, Reason: "不应进入模型的备注"})
	must(t, err)
	own, err := w.Call(ctx, "list_alerts", []byte(`{"owner":"me","rule_id":"R-001"}`))
	must(t, err)
	if len(own.Items) != 1 || own.Items[0].ID != id {
		t.Fatal(own)
	}
	if _, err := w.Call(ctx, "list_alerts", []byte(`{"owner":"admin"}`)); err != ErrParameters {
		t.Fatal(err)
	}
	h, err := w.Chat(ctx, ChatInput{Message: "查看处置历史", Context: &Target{"alert", id}}, nil)
	must(t, err)
	if !strings.Contains(h.Answer, "认领") || strings.Contains(encoded(h), "不应进入模型") {
		t.Fatal(h)
	}
	tasks, err := w.Call(ctx, "list_tasks", []byte("{}"))
	must(t, err)
	alerts, err := w.Chat(ctx, ChatInput{Message: "查看任务告警", Context: &tasks.Items[0].Target}, nil)
	must(t, err)
	if len(alerts.Items) != 2 {
		t.Fatal(alerts)
	}
	collector, err := collection.NewService(s.db, d, t.TempDir(), "")
	must(t, err)
	_, err = s.db.Exec(`INSERT INTO log_sources(id,source_ref,binding_hash,name,enabled,interval_seconds,format,year,timezone,row_version)
 VALUES('source','synthetic',printf('%064d',0),'private-name',1,60,'ssh_rfc3339',0,'',2)`)
	must(t, err)
	w.sources = collector
	w.permissions = append(w.permissions, "sources.read")
	target := Target{"source", "source"}
	detail, err := w.Chat(ctx, ChatInput{Skill: "source-health", Context: &target}, nil)
	must(t, err)
	if detail.Steps[0] != "get_source" || strings.Contains(encoded(detail), "private-name") {
		t.Fatal(detail)
	}
	for _, action := range []string{"test", "retry"} {
		name := "prepare_source_" + action
		raw := []byte(`{"id":"source"}`)
		admin := w
		admin.user = auth.User{ID: "admin", Role: auth.Admin}
		for _, denied := range []Workspace{w, admin} {
			if _, err := denied.Call(ctx, name, raw); err != ErrTool {
				t.Fatal(err)
			}
		}
		admin.permissions = append(admin.permissions, "sources."+action)
		if _, err := admin.resolve(references{"A1": {"alert", id}}, function{name, `{"id":"A1"}`}); err != ErrParameters {
			t.Fatal(err)
		}
		params, err := admin.resolve(references{"S1": target}, function{name, `{"id":"S1"}`})
		must(t, err)
		preview, err := admin.run(ctx, name, params)
		must(t, err)
		if preview.Proposal == nil || preview.Proposal.Action != action || preview.Proposal.Version != 2 {
			t.Fatal(preview)
		}
		var count int
		must(t, s.db.QueryRow("SELECT count(*) FROM collection_attempts").Scan(&count))
		if count != 0 {
			t.Fatal("预览触发采集")
		}
		if _, err := collector.Submit(ctx, "source", action, 2, "analyst", "denied", fmt.Sprintf("agent-%s", action)); !errors.Is(err, collection.ErrPermission) {
			t.Fatal(err)
		}
	}
	_, err = s.db.Exec("UPDATE log_sources SET enabled=0")
	must(t, err)
	w.user = auth.User{ID: "admin", Role: auth.Admin}
	w.permissions = append(w.permissions, "sources.retry")
	if _, err := w.Chat(ctx, ChatInput{Message: "重试当前采集", Context: &target}, nil); err != collection.ErrDisabled {
		t.Fatal(err)
	}
	w.permissions = append(w.permissions, "sources.test")
	// 只在隔离合成库入队，不启动采集进程。
	accepted, err := collector.Submit(ctx, "source", "test", 2, "admin", "confirmed", "agent-test")
	must(t, err)
	repeat, err := collector.Submit(ctx, "source", "test", 2, "admin", "again", "agent-test")
	must(t, err)
	if repeat.ID != accepted.ID {
		t.Fatal("重复创建测试")
	}
	if _, err := w.Chat(ctx, ChatInput{Message: "测试当前连接", Context: &target}, nil); err != collection.ErrBusy {
		t.Fatal(err)
	}
}
