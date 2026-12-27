package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/agent"
	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
)

func TestWorkspaceProtocol(t *testing.T) {
	ctx := t.Context()
	store, identity := newAdminIdentity(t, t.TempDir())
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) SELECT 'auditor','auditor',password_hash,'auditor',0 FROM users WHERE username='admin'`); err != nil {
		t.Fatal(err)
	}
	service, err := analysis.NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	collector, err := collection.NewService(store.DB, nil, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Dependencies{Auth: identity, Agent: agent.New(store.DB, service, agent.Config{}), Analysis: service, Collection: collector, PublicOrigin: testOrigin, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	session, token, err := identity.Login(ctx, "admin", testPassword, "127.0.0.1", "", "login")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: sessionCookie, Value: token}
	csrf := session.CSRFToken
	request := identityRequests(t, handler)
	const endpoint = "/agent/mcp"
	const ping = `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	for _, path := range []string{endpoint, "/agent/chat"} {
		request("POST", path, ping, testOrigin, csrf, nil, 401)
		request("POST", path, ping, testOrigin, "", cookie, 403)
		request("POST", path, ping, "https://invalid.example", csrf, cookie, 403)
	}
	request("GET", endpoint, "", testOrigin, "", cookie, 405)
	request("GET", endpoint, "", "https://invalid.example", "", cookie, 403)
	request("GET", "/agent", "", "", "", nil, 401)
	request("POST", "/agent/chat", `{"message":"你好"}`, testOrigin, csrf, cookie, 503)
	request("POST", "/agent/chat", `{"skill":"shift-briefing","role":"system"}`, testOrigin, csrf, cookie, 422)
	request("POST", "/agent/chat", `{"skill":"shift-briefing","skill":"task-review"}`, testOrigin, csrf, cookie, 422)
	request("POST", "/agent/chat", `{"skill":"task-review"}`, testOrigin, csrf, cookie, 200)
	request("POST", endpoint, "{", testOrigin, csrf, cookie, 400)
	request("POST", endpoint, `{"jsonrpc":"2.0","id":null,"method":"ping"}`, testOrigin, csrf, cookie, 400)
	request("POST", endpoint, `{"jsonrpc":"2.0","method":"ping","id":1,"id":2}`, testOrigin, csrf, cookie, 400)
	wrong := httptest.NewRequest("POST", testOrigin+"/api/v1"+endpoint, strings.NewReader(ping))
	wrong.Header.Set("MCP-Protocol-Version", "invalid")
	wrong.Header.Set("Content-Type", "application/json")
	wrong.Header.Set("Origin", testOrigin)
	wrong.Header.Set("X-CSRF-Token", csrf)
	wrong.AddCookie(cookie)
	denied := httptest.NewRecorder()
	handler.ServeHTTP(denied, wrong)
	if denied.Code != 400 || !strings.Contains(denied.Body.String(), "协议版本") {
		t.Fatal(denied.Code, denied.Body)
	}
	rpc := func(method, params, expected string) string {
		t.Helper()
		raw := fmt.Sprintf(`{"jsonrpc":"2.0","id":"check","method":%q,"params":%s}`, method, params)
		response := request("POST", endpoint, raw, testOrigin, csrf, cookie, 200)
		var body map[string]any
		text := response.Body.String()
		if json.Unmarshal(response.Body.Bytes(), &body) != nil || body["jsonrpc"] != "2.0" || body["id"] != "check" || body["data"] != nil || !strings.Contains(text, expected) {
			t.Fatalf("%s: %s", method, text)
		}
		return text
	}
	rpc("initialize", `{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}`, `"protocolVersion":"2025-11-25"`)
	initialized := request("POST", endpoint, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, testOrigin, csrf, cookie, 202)
	if initialized.Body.Len() != 0 {
		t.Fatal("通知不能含响应体")
	}
	rpc("ping", "{}", `"result":{}`)
	rpc("tools/list", "{}", `"prepare_rerun"`)
	rpc("tools/list", "{}", `"prepare_source_retry"`)
	rpc("tools/list", "{}", `"prepare_source_test"`)
	rpc("tools/list", "{}", `"prepare_alert_batch"`)
	rpc("tools/call", `{"name":"prepare_alert_batch","arguments":{"ids":["a","a"],"action":"claim"}}`, "-32602")
	rpc("tools/call", `{"name":"prepare_alert_batch","arguments":{"ids":["a"],"action":"claim"}}`, `"isError":true`)
	rpc("tools/call", `{"name":"list_alerts","arguments":{"limit":20,"status":"open"}}`, "共 0 条")
	rpc("prompts/get", `{"name":"alert-batch"}`, "prepare_alert_batch")
	rpc("resources/read", `{"uri":"netsentinel://skills/alert-batch/SKILL.md"}`, "name: alert-batch")
	rpc("tools/call", `{"name":"workspace_summary"}`, `"structuredContent"`)
	rpc("tools/call", `{"name":"list_sources","arguments":{"health":"failed"}}`, "本页有 0 个日志源")
	rpc("tools/call", `{"name":"get_alert","arguments":{"id":"missing"}}`, `"isError":true`)
	rpc("tools/call", `{"name":"list_alerts","arguments":{"offset":-1}}`, "-32602")
	rpc("tools/call", `{"name":"delete_user"}`, "-32602")
	rpc("resources/list", "{}", "netsentinel://skills/source-health/SKILL.md")
	rpc("resources/templates/list", "{}", `"resourceTemplates":[]`)
	rpc("resources/read", `{"uri":"netsentinel://skills/alert-triage/SKILL.md"}`, "name: alert-triage")
	rpc("resources/read", `{"uri":"file:///etc/passwd"}`, "-32002")
	rpc("prompts/list", "{}", "task-review")
	rpc("prompts/get", `{"name":"shift-briefing"}`, "workspace_summary")
	rpc("unsupported", "{}", "-32601")
	const thread = "3f895cb4-790e-4e44-a795-6263ae59f090"
	const path = "/agent/conversations/" + thread
	const create = `{"skill":"shift-briefing","conversation":{"id":"` + thread + `","row_version":0}}`
	const appendTurn = `{"message":"失败任务","conversation":{"id":"` + thread + `","row_version":1}}`
	const remove = `{"row_version":2}`
	request("GET", path, "", "", "", nil, 401)
	request("GET", "/agent/conversations?limit=1&limit=2", "", "", "", cookie, 422)
	request("POST", "/agent/chat", create, testOrigin, csrf, cookie, 200)
	request("POST", "/agent/chat", create, testOrigin, csrf, cookie, 409)
	request("POST", "/agent/chat", `{"history":[],`+appendTurn[1:], testOrigin, csrf, cookie, 422)
	request("POST", "/agent/chat", appendTurn, testOrigin, csrf, cookie, 200)
	summary := request("GET", "/agent/conversations?limit=1", "", "", "", cookie, 200).Body.String()
	if !strings.Contains(summary, "值班概览") || strings.Contains(summary, "失败任务") {
		t.Fatal(summary)
	}
	detail := request("GET", path, "", "", "", cookie, 200).Body.String()
	if !strings.Contains(detail, "失败任务") || !strings.Contains(detail, `"row_version":2`) {
		t.Fatal(detail)
	}
	request("DELETE", path, remove, testOrigin, "", cookie, 403)
	request("DELETE", path, remove, "https://invalid.example", csrf, cookie, 403)
	request("DELETE", path, `{"row_version":1}`, testOrigin, csrf, cookie, 409)
	adminCookie, adminCSRF := cookie, csrf
	session, token, err = identity.Login(ctx, "auditor", testPassword, "127.0.0.1", "", "login-auditor")
	if err != nil {
		t.Fatal(err)
	}
	csrf, cookie = session.CSRFToken, &http.Cookie{Name: sessionCookie, Value: token}
	if strings.Contains(rpc("tools/list", "{}", "list_alerts"), "prepare_") {
		t.Fatal("审计者发现了处置工具")
	}
	rpc("tools/call", `{"name":"prepare_alert","arguments":{"id":"a","action":"claim"}}`, "-32602")
	rpc("tools/call", `{"name":"prepare_alert_batch","arguments":{"ids":["a"],"action":"claim"}}`, "-32602")
	rpc("prompts/get", `{"name":"alert-batch"}`, "-32602")
	rpc("resources/read", `{"uri":"netsentinel://skills/alert-batch/SKILL.md"}`, "-32002")
	request("POST", "/agent/chat", `{"message":"批量认领"}`, testOrigin, csrf, cookie, 403)
	request("POST", "/agent/chat", `{"skill":"alert-batch"}`, testOrigin, csrf, cookie, 403)
	rpc("tools/call", `{"name":"prepare_source_retry","arguments":{"id":"s"}}`, "-32602")
	request("POST", "/agent/chat", `{"context":{"kind":"source","id":"s"},"message":"测试当前连接"}`, testOrigin, csrf, cookie, 403)
	request("GET", path, "", "", "", cookie, 404)
	if strings.Contains(request("GET", "/agent/conversations", "", "", "", cookie, 200).Body.String(), thread) {
		t.Fatal("跨账号获取对话标题")
	}
	request("DELETE", path, remove, testOrigin, csrf, cookie, 409)
	request("POST", "/agent/chat", appendTurn, testOrigin, csrf, cookie, 409)
	request("DELETE", path, remove, testOrigin, adminCSRF, adminCookie, 200)
	request("GET", path, "", "", "", adminCookie, 404)
	request("POST", "/agent/chat", `{"context":{"kind":"alert","id":"a"},"message":"认领当前告警"}`, testOrigin, csrf, cookie, 403)
}
