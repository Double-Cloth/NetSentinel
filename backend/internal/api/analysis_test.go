package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/agent"
	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
)

func TestAnalysisAPIRealWorkerAndPermissions(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, identity := newAdminIdentity(t, dir)
	for _, role := range []string{"analyst", "auditor"} {
		if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) SELECT ?,?,password_hash,?,0 FROM users WHERE username='admin'`, role, role, role); err != nil {
			t.Fatal(err)
		}
	}
	type client struct {
		session auth.Session
		token   string
	}
	clients := map[string]client{}
	for _, role := range []string{"admin", "analyst", "auditor"} {
		session, token, err := identity.Login(ctx, role, testPassword, "127.0.0.1", "", "login")
		if err != nil {
			t.Fatal(err)
		}
		clients[role] = client{session, token}
	}
	service, err := analysis.NewService(ctx, store.DB)
	if err != nil {
		t.Fatal(err)
	}
	datasets, err := dataset.NewService(store.DB, dir, service.EnqueueReady)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	workerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); service.Run(workerCtx, logger) }()
	defer func() { cancel(); <-done }()
	const origin = testOrigin
	collector, err := collection.NewService(store.DB, datasets, t.TempDir(), "192.0.2.0/24:22")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Dependencies{Auth: identity, Agent: agent.New(store.DB, service, agent.Config{}), Analysis: service, Datasets: datasets, Collection: collector, PublicOrigin: origin, Logger: logger})
	requestFor := func(t *testing.T, role, method, path string, body []byte, contentType, key string, csrf bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/api/v1"+path, bytes.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", contentType)
		if c, ok := clients[role]; ok {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: c.token})
			if csrf {
				r.Header.Set("X-CSRF-Token", c.session.CSRFToken)
			}
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s %s: %d，期望 %d: %s", role, method, path, w.Code, want, w.Body)
		}
		return w
	}
	request := func(role, method, path string, body []byte, contentType, key string, csrf bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		return requestFor(t, role, method, path, body, contentType, key, csrf, want)
	}
	t.Run("缺少任务编号不能扩大查询范围，写入不能忽略额外参数", func(t *testing.T) {
		requestFor(t, "auditor", "GET", "/tasks//alerts", nil, "", "", false, 404)
		for _, path := range []string{"/log-sources/options", "/log-sources/connection-options", "/log-sources/missing", "/log-sources/missing/attempts/id", "/rules/R-001/draft", "/registration-settings"} {
			requestFor(t, "admin", "GET", path+"?q=extra", nil, "", "", false, 422)
		}
		for _, path := range []string{"/tasks?dataset_id=extra", "/tasks/missing/rerun?rules=extra"} {
			requestFor(t, "admin", "POST", path, []byte("{}"), "application/json", "invalid-query", true, 422)
		}
	})
	t.Run("任务规则必须显式为非空数组或省略", func(t *testing.T) {
		for _, value := range []string{"null", "[]", "{}"} {
			body := []byte(`{"dataset_id":"missing","rules":` + value + `}`)
			requestFor(t, "analyst", "POST", "/tasks", body, "application/json", "invalid-rules", true, 422)
		}
	})
	t.Run("百条最长规则引用可进入数据集查找", func(t *testing.T) {
		refs := make([]analysis.RuleRef, 100)
		for i := range refs {
			refs[i] = analysis.RuleRef{RuleID: fmt.Sprintf("R%063d", i), Version: 1}
		}
		body, err := json.Marshal(map[string]any{"dataset_id": "missing", "rules": refs})
		if err != nil || len(body) <= 8192 {
			t.Fatal(len(body), err)
		}
		requestFor(t, "analyst", "POST", "/tasks", body, "application/json", "full-rules", true, 404)
		requestFor(t, "analyst", "POST", "/tasks", append(body, bytes.Repeat([]byte(" "), 16*1024)...), "application/json", "large-command", true, 422)
	})
	t.Run("工作台指标权限与范围", func(t *testing.T) {
		const path = "/metrics/summary"
		requestFor(t, "", "GET", path, nil, "", "", false, 401)
		for _, role := range []string{"admin", "analyst", "auditor"} {
			res := requestFor(t, role, "GET", path+"?from_us=0&to_us=0", nil, "", "", false, 200)
			if !strings.Contains(res.Body.String(), `"events_per_second":null`) || !strings.Contains(res.Body.String(), `"rule_hits":{}`) {
				t.Fatal(res.Body.String())
			}
		}
		for _, filter := range []string{"from_us=2&to_us=1", "from_us=one", "to_us=", "to_us=1&to_us=2", "limit=5", "offset=1", "user_id=admin"} {
			requestFor(t, "admin", "GET", path+"?"+filter, nil, "", "", false, 422)
		}
		requestFor(t, "admin", "POST", path, nil, "", "", false, 405)
		requestFor(t, "auditor", "GET", "/log-sources?order=attention&limit=5", nil, "", "", false, 200)
		requestFor(t, "admin", "GET", "/log-sources?order=unsupported", nil, "", "", false, 422)
	})
	t.Run("写接口权限矩阵", func(t *testing.T) {
		session, token, err := identity.Login(ctx, "admin", testPassword, "127.0.0.1", "", "matrix-login")
		if err != nil {
			t.Fatal(err)
		}
		clients["revoked"] = client{session, token}
		defer delete(clients, "revoked")
		requestFor(t, "revoked", "POST", "/auth/logout", nil, "", "", true, 204)

		for _, endpoint := range []struct {
			method, path string
			allowed      []string
		}{
			{"POST", "/users", []string{"admin"}},
			{"PATCH", "/users/fixture", []string{"admin"}},
			{"POST", "/datasets", []string{"admin"}},
			{"POST", "/datasets/purge", []string{"admin"}},
			{"DELETE", "/datasets/fixture", []string{"admin"}},
			{"PATCH", "/datasets/fixture", []string{"admin"}},
			{"PATCH", "/tasks/fixture", []string{"admin"}},
			{"DELETE", "/tasks/fixture", []string{"admin"}},
			{"DELETE", "/rules/R-001/draft", []string{"admin"}},
			{"DELETE", "/rules/R-001/published", []string{"admin"}},
			{"POST", "/log-sources", []string{"admin"}},
			{"PATCH", "/log-sources/fixture", []string{"admin"}},
			{"DELETE", "/log-sources/fixture", []string{"admin"}},
			{"POST", "/log-sources/fixture/test", []string{"admin"}},
			{"POST", "/log-sources/fixture/retry", []string{"admin"}},
			{"POST", "/rules", []string{"admin"}},
			{"PUT", "/rules/R-001/draft", []string{"admin"}},
			{"POST", "/rules/R-001/publish", []string{"admin"}},
			{"PATCH", "/rules/R-001/enabled", []string{"admin"}},
			{"PUT", "/rules/hosts/selection", []string{"admin"}},
			{"POST", "/alerts/fixture/assign", []string{"admin"}},
			{"POST", "/rules/validate", []string{"admin", "analyst"}},
			{"POST", "/rules/sandbox", []string{"admin", "analyst"}},
			{"POST", "/tasks", []string{"admin", "analyst"}},
			{"POST", "/tasks/fixture/rerun", []string{"admin", "analyst"}},
			{"POST", "/alerts/fixture/claim", []string{"admin", "analyst"}},
			{"POST", "/alerts/fixture/actions", []string{"admin", "analyst"}},
			{"POST", "/alerts/fixture/investigations", []string{"admin", "analyst"}},
			{"POST", "/investigations/fixture/cancel", []string{"admin", "analyst"}},
			{"POST", "/auth/logout", []string{"admin", "analyst", "auditor"}},
		} {
			check := func(role string, csrf bool, want int, code string) {
				t.Helper()
				w := requestFor(t, role, endpoint.method, endpoint.path, nil, "application/json", "rbac-matrix-key", csrf, want)
				if code == "" {
					return
				}
				var envelope response
				if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || envelope.Error == nil || envelope.Error.Code != code {
					t.Fatalf("%s %s %s: 应返回 %s: %s", role, endpoint.method, endpoint.path, code, w.Body)
				}
			}
			check("", true, 401, "AUTH_REQUIRED")
			check("revoked", true, 401, "AUTH_REQUIRED")
			for _, role := range []string{"admin", "analyst", "auditor"} {
				if !slices.Contains(endpoint.allowed, role) {
					check(role, true, 403, "PERMISSION_DENIED")
					continue
				}
				check(role, false, 403, "CSRF_INVALID")
				if endpoint.method == "DELETE" && endpoint.path == "/datasets/fixture" {
					// 单项数据集删除无需正文，通过授权后检查对象是否存在。
					check(role, true, 404, "NOT_FOUND")
				} else if endpoint.path != "/auth/logout" {
					// 空请求体在通过授权后进入输入校验，不产生业务变更。
					check(role, true, 422, "")
				}
			}
		}
	})
	read := func(role, path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		return request(role, "GET", path, nil, "", "", false, want)
	}
	write := func(role, path, body, key string, want int) *httptest.ResponseRecorder {
		t.Helper()
		return request(role, "POST", path, []byte(body), "application/json", key, true, want)
	}
	for _, path := range []string{"/rules", "/tasks", "/alerts", "/alerts/missing/evidence"} {
		read("", path, 401)
		read("auditor", path, func() int {
			if path == "/alerts/missing/evidence" {
				return 404
			}
			return 200
		}())
	}
	read("", "/log-sources", 401)
	read("auditor", "/log-sources", 200)
	read("auditor", "/log-sources/options", 403)
	read("analyst", "/log-sources/options", 403)
	read("admin", "/log-sources/options", 200)
	read("", "/log-sources/connection-options", 401)
	read("auditor", "/log-sources/connection-options", 403)
	read("analyst", "/log-sources/connection-options", 403)
	read("admin", "/log-sources/connection-options", 200)
	write("auditor", "/log-sources", `{}`, "source-denied", 403)
	request("admin", "POST", "/log-sources", []byte(`{}`), "application/json", "source-denied", false, 403)
	write("admin", "/log-sources", `{"source_ref":"unknown","address":"192.0.2.1"}`, "source-invalid", 422)
	write("admin", "/log-sources", `{"source_ref":"unknown","name":"host","format":"ssh_rfc3339","interval_seconds":30}`, "source-missing", 422)

	created := write("admin", "/log-sources", `{"name":"pending-host","format":"ssh_rfc3339","interval_seconds":30}`, "source-create", 201)
	var added struct{ Data collection.Source }
	if err := json.Unmarshal(created.Body.Bytes(), &added); err != nil || added.Data.ID == "" {
		t.Fatal(created.Body.String())
	}
	host := "/log-sources/" + added.Data.ID
	t.Run("连接字段仅向管理员提供，拒绝未授权的连接变更", func(t *testing.T) {
		payload := []byte(`{"name":"host","format":"ssh_rfc3339","interval_seconds":60,"row_version":1,"connection":{"address":"192.0.3.1:22","user":"reader","log_path":"/export/log","generation_path":"/export/marker","host_key_file":"host.pub","private_key_file":"reader"}}`)
		requestFor(t, "admin", "PATCH", host, payload, "application/json", "", false, 403)
		requestFor(t, "analyst", "PATCH", host, payload, "application/json", "", true, 403)
		invalid := requestFor(t, "admin", "PATCH", host, payload, "application/json", "", true, 422)
		if !strings.Contains(invalid.Body.String(), "/connection/address") {
			t.Fatal(invalid.Body.String())
		}
		if _, err := store.DB.Exec(`UPDATE log_sources SET source_ref='direct:'||id,connection_json=json_extract(?, '$.connection') WHERE id=?`, string(payload), added.Data.ID); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			role, path string
			visible    bool
		}{
			{"admin", host, true}, {"admin", "/log-sources", false}, {"auditor", host, false}, {"analyst", host, false},
		} {
			body := requestFor(t, tc.role, "GET", tc.path, nil, "", "", false, 200).Body.String()
			if strings.Contains(body, "/export/log") != tc.visible {
				t.Fatal(tc.role, tc.path, body)
			}
		}
	})
	request("admin", "DELETE", host, []byte(`{}`), "application/json", "", true, 422)
	request("admin", "DELETE", host, []byte(`{"row_version":2}`), "application/json", "", true, 409)
	deleted := request("admin", "DELETE", host, []byte(`{"row_version":1}`), "application/json", "", true, 200)
	if !strings.Contains(deleted.Body.String(), `"deleted":true`) || !strings.Contains(read("auditor", host, 200).Body.String(), `"health":"deleted"`) {
		t.Fatal("删除后应能只读查看主机历史")
	}

	spec, err := os.ReadFile("../analysis/r001.json")
	if err != nil {
		t.Fatal(err)
	}
	write("auditor", "/rules/validate", string(spec), "", 403)
	write("analyst", "/rules/validate", string(spec), "", 200)
	unknown := bytes.Replace(spec, []byte(`"threshold": 5`), []byte(`"threshold": 5,"field/extra":true`), 1)
	responseValidation := write("analyst", "/rules/validate", string(unknown), "", 422)
	if !bytes.Contains(responseValidation.Body.Bytes(), []byte(`"/field~1extra"`)) {
		t.Fatal(responseValidation.Body.String())
	}
	draftPath := "/rules/R-001/draft"
	draftBody := fmt.Appendf(nil, `{"draft_revision":0,"spec":%s}`, spec)
	request("analyst", "PUT", draftPath, draftBody, "application/json", "", true, 403)
	request("admin", "PUT", draftPath, draftBody, "application/json", "", false, 403)
	request("admin", "PUT", draftPath, draftBody, "application/json", "", true, 200)
	request("admin", "PUT", draftPath, draftBody, "application/json", "", true, 409)
	changed := bytes.Replace(spec, []byte(`"threshold": 5`), []byte(`"threshold": 10`), 1)
	second := fmt.Appendf(nil, `{"draft_revision":1,"spec":%s}`, changed)
	request("admin", "PUT", draftPath, second, "application/json", "", true, 200)
	read("auditor", draftPath, 403)
	read("admin", draftPath, 200)
	read("admin", "/rules/drafts", 200)
	write("auditor", "/tasks", `{}`, "denied-key", 403)
	write("admin", "/rules", `{}`, "", 422)
	request("admin", "POST", "/tasks", []byte(`{}`), "application/json", "csrf-key", false, 403)
	write("admin", "/tasks", `{}`, "", 422)
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	body, kind := uploadBody(t, `{"format":"ssh_rfc3339","source_host":"server-node-01"}`, string(raw))
	response := request("admin", "POST", "/datasets", body, kind, "", true, 201)
	var imported struct {
		Data dataset.ImportResult `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &imported); err != nil {
		t.Fatal(err)
	}
	datasetID := imported.Data.Dataset.ID
	decodeTask := func(w *httptest.ResponseRecorder) analysis.Task {
		t.Helper()
		var result struct {
			Data analysis.Task `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	input := fmt.Sprintf(`{"dataset_id":%q}`, datasetID)
	manual := decodeTask(write("analyst", "/tasks", input, "manual-api-key", 202))
	duplicate := decodeTask(write("analyst", "/tasks", input, "manual-api-key", 202))
	if manual.ID != duplicate.ID {
		t.Fatal("重复请求未返回原任务")
	}
	write("analyst", "/tasks", `{"dataset_id":"other"}`, "manual-api-key", 409)
	write("admin", "/tasks", fmt.Sprintf(`{"dataset_id":%q,"rules":[{"rule_id":"R-002","version":1}]}`, datasetID), "invalid-rule-key", 422)
	deadline := time.Now().Add(15 * time.Second)
	for {
		manual = decodeTask(read("auditor", "/tasks/"+manual.ID, 200))
		if manual.Status == "succeeded" {
			break
		}
		if manual.Status == "failed" || time.Now().After(deadline) {
			t.Fatal("后台分析未成功", manual)
		}
		time.Sleep(10 * time.Millisecond)
	}
	rerun := decodeTask(write("analyst", "/tasks/"+manual.ID+"/rerun", `{}`, "rerun-api-key", 202))
	if rerun.SnapshotHash != manual.SnapshotHash {
		t.Fatal("重跑快照变化")
	}
	var alerts struct {
		Data analysis.AlertPage `json:"data"`
	}
	w := read("auditor", "/alerts?src_ip=192.0.2.10&rule_id=R-001&severity=medium", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &alerts); err != nil || len(alerts.Data.Items) != 1 || alerts.Data.Total != 1 {
		t.Fatal("真实告警缺失", w.Body, err)
	}
	alert := alerts.Data.Items[0]
	if len(alert.Finding.Evidence) != 5 {
		t.Fatal("默认视图缺失完整证据")
	}
	for _, path := range []string{"/alerts?view=summary&status=active", "/tasks/" + manual.ID + "/alerts?view=summary"} {
		response := read("auditor", path, 200)
		var compact struct {
			Data analysis.AlertList[analysis.FindingSummary]
		}
		if err := json.Unmarshal(response.Body.Bytes(), &compact); err != nil || len(compact.Data.Items) != 1 || compact.Data.Total != 1 || strings.Contains(response.Body.String(), `"evidence"`) {
			t.Fatal("告警摘要响应异常", response.Body, err)
		}
		got := compact.Data.Items[0]
		f := alert.Finding
		if got.ID != alert.ID || got.Status != alert.Status || got.Finding.RuleID != f.RuleID || got.Finding.RuleVersion != f.RuleVersion || got.Finding.Severity != f.Severity || got.Finding.TriggerTimeUS != f.TriggerTimeUS || !slices.Equal(got.Finding.GroupValues, f.GroupValues) {
			t.Fatal("摘要与详情不一致", got)
		}
		t.Logf("合成 R-001 列表完整响应 %d 字节，摘要 %d 字节", w.Body.Len(), response.Body.Len())
	}
	for _, path := range []string{"/alerts?view=unknown", "/alerts?view=", "/alerts?view=summary&view=summary", "/tasks?view=summary", "/alerts?status=%zz", "/datasets?source=ssh;limit=1", "/audit-logs?from_us=%gg"} {
		read("admin", path, 422)
	}
	write("analyst", "/tasks/"+manual.ID+"/rerun", "null", "null-body-key", 422)

	for _, path := range []string{"/alerts?status=active&offset=1", "/tasks/" + manual.ID + "/alerts?offset=1"} {
		w := read("analyst", path, 200)
		if err := json.Unmarshal(w.Body.Bytes(), &alerts); err != nil || alerts.Data.Total != 1 || alerts.Data.Items == nil || len(alerts.Data.Items) != 0 || alerts.Data.HasMore {
			t.Fatal("空页未保留实际总数", path, w.Body, err)
		}
	}
	read("analyst", "/alerts/"+alert.ID, 200)
	investigations := "/alerts/" + alert.ID + "/investigations"
	read("auditor", investigations, 200)
	read("auditor", investigations+"?limit=5&limit=1", 422)
	read("", "/investigations/unknown", 401)
	read("auditor", "/investigations/unknown", 404)
	write("analyst", investigations, `{"goal":"related","goal":"explain"}`, "test-agent", 422)
	write("admin", investigations, `{"goal":"related"}`, "test-agent", 503)
	read("auditor", "/alerts/"+alert.ID+"/evidence?limit=2", 200)
	read("auditor", "/tasks/"+manual.ID+"/alerts", 200)
	read("auditor", "/alerts?from_us=2&to_us=1", 422)
	read("auditor", "/tasks?limit=1&limit=2", 422)
	read("auditor", "/alerts?unknown=1", 422)
	for _, query := range []string{"source_host=a&source_host=b", "source_host=%ff", "source_host=%00", "source_host=" + strings.Repeat("a", 8193)} {
		read("auditor", "/tasks?"+query, 422)
		read("auditor", "/alerts?"+query, 422)
	}
	read("auditor", "/rules/hosts/list?limit=1", 200)
	const hostPath = "/rules/hosts/selection?source_host=server-node-01&source=ssh"
	read("auditor", hostPath+"&source=ssh", 422)
	read("auditor", hostPath, 200)
	request("analyst", "PUT", hostPath, []byte("{}"), "application/json", "", true, 403)
	request("admin", "PUT", hostPath, []byte("{}"), "application/json", "", false, 403)
	request("admin", "PUT", hostPath, []byte("{}"), "application/json", "", true, 422)
	for _, tc := range []struct {
		host string
		want int
	}{{"NoDe", 1}, {"server-node-01", 1}, {"web", 0}, {"%25", 0}, {"_", 0}} {
		hostAlerts := read("auditor", "/alerts?view=summary&source_host="+tc.host, 200)
		var resultAlerts struct {
			Data analysis.AlertList[analysis.FindingSummary]
		}
		if err := json.Unmarshal(hostAlerts.Body.Bytes(), &resultAlerts); err != nil || resultAlerts.Data.Total != tc.want || (tc.want == 1 && resultAlerts.Data.Items[0].SourceHost != "server-node-01") {
			t.Fatal("告警主机筛选错误", tc, err)
		}
		response := read("auditor", "/tasks?status=succeeded&limit=1&dataset_id="+manual.DatasetID+"&source_host="+tc.host, 200)
		var result struct {
			Data pagination.Page[analysis.Task]
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || len(result.Data.Items) != tc.want {
			t.Fatalf("主机筛选 %q 返回 %d 条任务，期望 %d，错误 %v", tc.host, len(result.Data.Items), tc.want, err)
		}
	}
	read("auditor", "/tasks?status=unknown", 422)
	read("auditor", "/tasks?src_ip=192.0.2.10", 422)
	read("auditor", "/alerts?severity=unknown", 422)
	read("auditor", "/alerts/"+alert.ID+"?status=open", 422)
	read("auditor", "/alerts/"+alert.ID+"/evidence?severity=medium", 422)
	read("auditor", "/tasks/missing", 404)
	read("auditor", "/rules/R-001/versions/1", 200)
	{
		const publishPath = "/rules/R-001/publish"
		const publish = `{"draft_revision":2,"row_version":1}`
		write("analyst", publishPath, publish, "", 403)
		write("auditor", publishPath, publish, "", 403)
		request("admin", "POST", publishPath, []byte(publish), "application/json", "", false, 403)
		write("admin", publishPath, `{"draft_revision":1,"row_version":1}`, "", 409)
		w := write("admin", publishPath, publish, "", 201)
		var published struct{ Data analysis.PublishedRule }
		if err := json.Unmarshal(w.Body.Bytes(), &published); err != nil || published.Data.Snapshot.Version != 2 || published.Data.RowVersion != 2 ||
			!published.Data.Enabled || published.Data.PublishedBy == nil || *published.Data.PublishedBy != clients["admin"].session.User.ID ||
			published.Data.PublishedByUsername == nil || *published.Data.PublishedByUsername != "admin" {
			t.Fatal("发布元数据错误", w.Body, err)
		}
		write("admin", publishPath, `{"draft_revision":2,"row_version":2}`, "", 409)
		current := decodeTask(write("analyst", "/tasks", input, "task-published-v2", 202))
		if current.Snapshot.Rule.Version != 2 {
			t.Fatal("默认复核未冻结最新发布版本", current)
		}
		const enabledPath = "/rules/R-001/enabled"
		disabled := []byte(`{"enabled":false,"row_version":2}`)
		request("admin", "PATCH", enabledPath, disabled, "application/json", "", false, 403)
		request("analyst", "PATCH", enabledPath, disabled, "application/json", "", true, 403)
		request("admin", "PATCH", enabledPath, disabled, "application/json", "", true, 200)
		request("admin", "PATCH", enabledPath, disabled, "application/json", "", true, 409)
		if reply := write("analyst", "/tasks", input, "task-with-disabled", 422); !bytes.Contains(reply.Body.Bytes(), []byte("NO_MATCHING_RULES")) {
			t.Fatal("无适用规则时缺少明确错误", reply.Body)
		}
		archived := fmt.Sprintf(`{"dataset_id":%q,"rules":[{"rule_id":"R-001","version":1}]}`, datasetID)
		pinned := decodeTask(write("analyst", "/tasks", archived, "task-pinned-v1", 202))
		if pinned.SnapshotHash != manual.SnapshotHash {
			t.Fatal("显式复核历史版本未保留原规则", pinned)
		}
		write("analyst", "/tasks", archived, "task-published-v2", 409)
		w = read("auditor", "/rules?source=ssh&type=count&enabled=true", 200)
		if !bytes.Contains(w.Body.Bytes(), []byte(`"data":[]`)) {
			t.Fatal("已停用规则仍被筛出", w.Body)
		}
		ret := read("auditor", "/rules/R-001", 200)
		if bytes.Contains(ret.Body.Bytes(), []byte(`"draft":`)) {
			t.Fatal("审计者获得未发布草稿")
		}
		read("auditor", "/rules/R-001/versions?limit=1&offset=1", 200)
		read("auditor", "/rules/R-001/versions/1", 200)
		read("analyst", "/rules/R-001/versions/2", 200)
		read("auditor", "/rules/R-001/versions/3", 404)
		read("auditor", "/rules?enabled=invalid", 422)
	}
	// 已有合法规则 ID 可能与静态入口同名，每一步均存在无歧义路径。
	for _, id := range []string{"sandbox", "drafts", "validate"} {
		raw := bytes.ReplaceAll(spec, []byte("R-001"), []byte(id))
		write("admin", "/rules", string(raw), "", 201)
		prefix := "/rules/" + id
		read("admin", prefix+"/draft", 200)
		write("admin", prefix+"/publish", `{"draft_revision":1,"row_version":0}`, "", 201)
		latest := read("auditor", prefix+"/versions?limit=1", 200)
		version := read("auditor", prefix+"/versions/1", 200)
		if !bytes.Contains(latest.Body.Bytes(), []byte(`"rule_id":"`+id+`"`)) || !bytes.Contains(version.Body.Bytes(), []byte(`"rule_id":"`+id+`"`)) {
			t.Fatal("规则名与静态路径冲突", id)
		}
		request("admin", "PATCH", prefix+"/enabled", []byte(`{"enabled":false,"row_version":1}`), "application/json", "", true, 200)
	}
	sandboxBody := fmt.Sprintf(`{"dataset_id":%q,"spec":%s}`, datasetID, spec)
	write("", "/rules/sandbox", sandboxBody, "sandbox-api-key", 401)
	write("auditor", "/rules/sandbox", sandboxBody, "sandbox-api-key", 403)
	request("analyst", "POST", "/rules/sandbox", []byte(sandboxBody), "application/json", "sandbox-api-key", false, 403)
	write("analyst", "/rules/sandbox", sandboxBody, "", 422)
	write("analyst", "/rules/sandbox", `{}`, "sandbox-bad-key", 422)
	write("analyst", "/rules/sandbox", `{"dataset_id":"missing","spec":{}}`, "sandbox-invalid", 422)
	invalidSandbox := fmt.Sprintf(`{"dataset_id":%q,"spec":%s}`, datasetID, unknown)
	bad := write("analyst", "/rules/sandbox", invalidSandbox, "sandbox-invalid", 422)
	if !bytes.Contains(bad.Body.Bytes(), []byte(`"/field~1extra"`)) {
		t.Fatal(bad.Body.String())
	}
	decodeSandbox := func(w *httptest.ResponseRecorder) analysis.SandboxTask {
		t.Helper()
		var body struct {
			Data analysis.SandboxTask `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	sandbox := decodeSandbox(write("analyst", "/rules/sandbox", sandboxBody, "sandbox-api-key", 202))
	duplicateSandbox := decodeSandbox(write("analyst", "/rules/sandbox", sandboxBody, "sandbox-api-key", 202))
	if sandbox.ID != duplicateSandbox.ID {
		t.Fatal("沙箱重复提交未复用")
	}
	read("auditor", "/rules/sandbox/"+sandbox.ID, 403)
	read("", "/rules/sandbox/"+sandbox.ID, 401)
	read("admin", "/rules/sandbox/"+sandbox.ID, 200)
	read("admin", "/rules/sandbox/"+sandbox.ID+"?unexpected=1", 422)
	read("admin", "/rules/sandbox/missing", 404)
	write("analyst", "/rules/sandbox/"+sandbox.ID, `{}`, "sandbox-method", 405)
	changedBody := bytes.Replace([]byte(sandboxBody), []byte(`"threshold": 5`), []byte(`"threshold": 6`), 1)
	write("analyst", "/rules/sandbox", string(changedBody), "sandbox-api-key", 409)
	sandboxDeadline := time.Now().Add(15 * time.Second)
	for {
		sandbox = decodeSandbox(read("analyst", "/rules/sandbox/"+sandbox.ID, 200))
		if sandbox.Status == "succeeded" {
			break
		}
		if sandbox.Status == "failed" || time.Now().After(sandboxDeadline) {
			t.Fatal("沙箱未成功", sandbox)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(sandbox.Findings) != 1 || sandbox.Findings[0].RuleVersion != 0 || len(sandbox.Findings[0].Evidence) != 5 {
		t.Fatal(sandbox)
	}
	write("analyst", "/rules/sandbox", `{}`, "", 422)
	actionPrefix := "/alerts/" + alert.ID
	read("", actionPrefix+"/actions", 401)
	read("auditor", actionPrefix+"/actions", 200)
	read("analyst", "/alerts/assignees", 403)
	read("auditor", "/alerts/assignees", 403)
	read("admin", "/alerts/assignees?limit=1", 200)
	read("admin", "/alerts/assignees?unknown=1", 422)
	read("admin", actionPrefix+"/claim", 405)
	read("admin", actionPrefix+"/actions?limit=0", 422)
	read("admin", "/alerts/missing/actions", 404)
	claimBody := `{"row_version":1}`
	write("", actionPrefix+"/claim", claimBody, "claim-api-key", 401)
	write("auditor", actionPrefix+"/claim", claimBody, "claim-api-key", 403)
	request("analyst", "POST", actionPrefix+"/claim", []byte(claimBody), "application/json", "claim-api-key", false, 403)
	request("analyst", "PATCH", actionPrefix+"/claim", []byte(claimBody), "application/json", "claim-api-key", true, 405)
	write("analyst", actionPrefix+"/claim", claimBody, "", 422)
	write("analyst", actionPrefix+"/claim", `{"row_version":1,"unexpected":true}`, "claim-bad", 422)
	write("analyst", actionPrefix+"/claim", `{"row_version":0}`, "claim-bad", 422)
	decodeAction := func(w *httptest.ResponseRecorder) analysis.AlertAction {
		t.Helper()
		var body struct {
			Data analysis.AlertAction `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	claim := decodeAction(write("analyst", actionPrefix+"/claim", claimBody, "claim-api-key", 200))
	retriedClaim := decodeAction(write("analyst", actionPrefix+"/claim", claimBody, "claim-api-key", 200))
	if claim.ID != retriedClaim.ID || claim.ToAssigneeID != clients["analyst"].session.User.ID || claim.RowVersion != 2 {
		t.Fatal(claim, retriedClaim)
	}
	write("admin", actionPrefix+"/claim", claimBody, "stale-claim-key", 409)
	write("analyst", actionPrefix+"/actions", `{"action":"claim","row_version":2}`, "wrong-action", 422)
	write("analyst", actionPrefix+"/actions", `{"action":"comment","row_version":2,"reason":" "}`, "empty-comment", 422)
	assignBody := fmt.Sprintf(`{"assignee_id":%q,"row_version":2,"reason":"管理员跟进"}`, clients["admin"].session.User.ID)
	write("analyst", actionPrefix+"/assign", assignBody, "assign-api-key", 403)
	write("admin", actionPrefix+"/assign", assignBody, "assign-api-key", 200)
	write("analyst", actionPrefix+"/actions", `{"action":"close","row_version":2,"reason":"读取后发生转派"}`, "stale-owner-key", 403)
	write("analyst", actionPrefix+"/actions", `{"action":"close","row_version":3,"reason":"已转派后无权处置"}`, "old-owner-key", 403)
	write("admin", actionPrefix+"/actions", `{"action":"false_positive","row_version":2,"reason":"旧版本"}`, "stale-action", 409)
	write("admin", actionPrefix+"/actions", `{"action":"false_positive","row_version":3,"reason":"合成验证样本"}`, "false-positive-api", 200)
	write("admin", actionPrefix+"/actions", `{"action":"close","row_version":4,"reason":"不可改变终态"}`, "terminal-api", 409)
	terminalComment := `{"action":"comment","row_version":4,"reason":"补充人工排查结果"}`
	auditFrom := time.Now().UnixMicro()
	firstComment := write("admin", actionPrefix+"/actions", terminalComment, "terminal-comment-api", 200)
	comment := decodeAction(firstComment)
	duplicateComment := decodeAction(write("admin", actionPrefix+"/actions", terminalComment, "terminal-comment-api", 200))
	if comment.ID != duplicateComment.ID || comment.RowVersion != 5 {
		t.Fatal(comment, duplicateComment)
	}
	write("admin", actionPrefix+"/actions", `{"action":"comment","row_version":4,"reason":"改变原请求"}`, "terminal-comment-api", 409)
	auditFilters := url.Values{
		"actor_id":    {clients["admin"].session.User.ID},
		"action":      {"alert.comment"},
		"object_type": {"alert"},
		"object_id":   {alert.ID},
		"from_us":     {fmt.Sprint(auditFrom)},
		"to_us":       {fmt.Sprint(time.Now().UnixMicro())},
	}
	auditResponse := read("auditor", "/audit-logs?"+auditFilters.Encode(), 200)
	var auditPage struct {
		Data pagination.Page[auth.AuditEntry] `json:"data"`
	}
	if err := json.Unmarshal(auditResponse.Body.Bytes(), &auditPage); err != nil || len(auditPage.Data.Items) != 1 {
		t.Fatalf("处置及其重试应对应一条审计记录: %s (%v)", auditResponse.Body, err)
	}
	entry := auditPage.Data.Items[0]
	if entry.RequestID != firstComment.Header().Get("X-Request-ID") || entry.ActorID != clients["admin"].session.User.ID ||
		entry.ObjectID != alert.ID || entry.Result != "success" {
		t.Fatalf("审计记录未关联原请求: %+v", entry)
	}
	var change struct {
		ActionID   string `json:"action_id"`
		RowVersion int64  `json:"row_version"`
	}
	if err := json.Unmarshal(entry.Change, &change); err != nil || change.ActionID != comment.ID || change.RowVersion != comment.RowVersion ||
		bytes.Contains(entry.Change, []byte(comment.Reason)) {
		t.Fatalf("审计摘要应包含处置标识和版本，省略理由正文: %s (%v)", entry.Change, err)
	}
	historyResponse := read("auditor", actionPrefix+"/actions?limit=1&offset=1", 200)
	var actionHistory struct {
		Data pagination.Page[analysis.AlertAction] `json:"data"`
	}
	if err := json.Unmarshal(historyResponse.Body.Bytes(), &actionHistory); err != nil || !actionHistory.Data.HasMore || len(actionHistory.Data.Items) != 1 || actionHistory.Data.Items[0].Action != "false_positive" {
		t.Fatal(historyResponse.Body.String(), err)
	}
	ownedResponse := read("auditor", "/alerts?assignee_id="+clients["admin"].session.User.ID+"&status=false_positive", 200)
	if !bytes.Contains(ownedResponse.Body.Bytes(), []byte(alert.ID)) {
		t.Fatal("负责人筛选缺失", ownedResponse.Body.String())
	}
	finalRerun := decodeTask(write("analyst", "/tasks/"+manual.ID+"/rerun", `{}`, "disposed-rerun-api", 202))
	finalDeadline := time.Now().Add(15 * time.Second)
	for {
		finalRerun = decodeTask(read("auditor", "/tasks/"+finalRerun.ID, 200))
		if finalRerun.Status == "succeeded" {
			break
		}
		if finalRerun.Status == "failed" || time.Now().After(finalDeadline) {
			t.Fatal("处置后重跑失败", finalRerun)
		}
		time.Sleep(10 * time.Millisecond)
	}
	finalAlert := read("auditor", actionPrefix, 200)
	var disposed struct {
		Data analysis.Alert `json:"data"`
	}
	if err := json.Unmarshal(finalAlert.Body.Bytes(), &disposed); err != nil || disposed.Data.RowVersion != 5 || disposed.Data.Status != "false_positive" || disposed.Data.AssigneeID != clients["admin"].session.User.ID || finalRerun.ReusedAlerts != 1 {
		t.Fatal("重跑改变处置", finalAlert.Body.String(), err)
	}

	t.Run("筛选、编辑名称和逻辑删除不改变历史快照", func(t *testing.T) {
		for _, path := range []string{"/users?q=a&q=b", "/users?role=bad", "/log-sources?health=bad", "/datasets?origin=bad", "/tasks?from_us=2&to_us=1", "/rules?severity=invalid", "/rules/drafts?q=%ZZ"} {
			read("admin", path, 422)
		}
		for _, tc := range []struct {
			path, id string
			version  int
		}{{"/datasets", datasetID, 0}, {"/tasks", manual.ID, 1}} {
			body := []byte(fmt.Sprintf(`{"display_name":"alpha_%%","row_version":%d}`, tc.version))
			request("analyst", "PATCH", tc.path+"/"+tc.id, body, "application/json", "", true, 403)
			request("admin", "PATCH", tc.path+"/"+tc.id, body, "application/json", "", false, 403)
			request("admin", "PATCH", tc.path+"/"+tc.id, body, "application/json", "", true, 200)
			request("admin", "PATCH", tc.path+"/"+tc.id, body, "application/json", "", true, 409)
			page := read("auditor", tc.path+"?q=ALPHA_%25&origin=manual&from_us=0&limit=1", 200)
			if !bytes.Contains(page.Body.Bytes(), []byte(tc.id)) {
				t.Fatal(page.Body)
			}
		}
		del := func(path, body string, expected int) {
			request("admin", "DELETE", path, []byte(body), "application/json", "", true, expected)
		}
		del("/tasks/"+manual.ID, `{"row_version":1}`, 409)
		del("/tasks/"+manual.ID, `{"row_version":2}`, 200)
		if bytes.Contains(read("admin", "/tasks?q=alpha", 200).Body.Bytes(), []byte(manual.ID)) {
			t.Fatal("任务仍可见")
		}
		if archived := decodeTask(read("auditor", "/tasks/"+manual.ID, 200)); !archived.Deleted || archived.SnapshotHash != manual.SnapshotHash {
			t.Fatal(archived)
		}
		del("/rules/R-001/published", `{"row_version":3}`, 200)
		if !bytes.Contains(read("admin", "/rules?q=R-001&deleted=true", 200).Body.Bytes(), []byte("R-001")) {
			t.Fatal("缺少已删除规则")
		}
		read("auditor", "/rules/R-001/versions/1", 200)
		del("/rules/R-001/draft", `{"draft_revision":2}`, 200)
		read("admin", "/rules/R-001/draft", 404)
		w := write("admin", "/rules", string(spec), "", 201)
		if !bytes.Contains(w.Body.Bytes(), []byte(`"draft_revision":3`)) {
			t.Fatal(w.Body)
		}
		del("/rules/R-001/draft", `{"draft_revision":2}`, 409)
		request("admin", "PATCH", "/rules/R-001/enabled", []byte(`{"enabled":true,"row_version":4}`), "application/json", "", true, 200)
		if !bytes.Contains(read("auditor", "/rules?q=r-001&enabled=true", 200).Body.Bytes(), []byte("R-001")) {
			t.Fatal("未恢复规则")
		}
		request("admin", "PATCH", "/rules/R-001/enabled", []byte(`{"enabled":false,"row_version":5}`), "application/json", "", true, 200)
		var audits int
		if err := store.DB.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action IN ('dataset.rename','task.rename','task.delete','rule.delete','rule.draft.delete') AND result='success'`).Scan(&audits); err != nil || audits != 5 {
			t.Fatal(audits, err)
		}
	})
	t.Run("全量清除移除手动复核、已隐藏任务与重跑结果", func(t *testing.T) {
		var preview struct{ Data dataset.PurgeScope }
		res := read("admin", "/datasets/purge", 200)
		if err := json.Unmarshal(res.Body.Bytes(), &preview); err != nil || preview.Data.Tasks < 3 {
			t.Fatal(res.Body, err)
		}
		write("admin", "/datasets/purge", fmt.Sprintf(`{"revision":%q,"confirmation":"清除全部日志"}`, preview.Data.Revision), "", 200)
		for _, role := range []string{"admin", "analyst", "auditor"} {
			if page := read(role, "/tasks", 200); !bytes.Contains(page.Body.Bytes(), []byte(`"items":[]`)) {
				t.Fatal(page.Body)
			}
			read(role, "/tasks/"+manual.ID, 404)
			read(role, "/tasks/"+finalRerun.ID, 404)
		}
		write("analyst", "/tasks/"+manual.ID+"/rerun", `{}`, "disposed-rerun-api", 404)
		if !bytes.Contains(read("auditor", "/audit-logs?action=dataset.purge", 200).Body.Bytes(), []byte(`"action":"dataset.purge"`)) {
			t.Fatal("清除审计缺失")
		}
	})

	t.Run("v0.2 已发布规则和原文证据", func(t *testing.T) {
		var nginx strings.Builder
		for i := range 20 {
			fmt.Fprintf(&nginx, `{"time_iso8601":"2026-11-26T02:00:%02dZ","remote_addr":"192.0.2.20","request_method":"GET","request_uri":"/fixture/%02d","status":404,"body_bytes_sent":0}`+"\n", i, i)
		}
		ssh := string(raw) + "2026-11-26T10:05:00+08:00 server-node-01 sshd[21006]: Accepted password for root from 192.0.2.10 port 49106 ssh2\n"
		for _, vector := range []struct {
			ruleID, config, input string
			evidenceCount         int
		}{
			{"R-002", `{"format":"nginx_json_v1","source_host":"web-node-01"}`, nginx.String(), 20},
			{"R-003", `{"format":"ssh_rfc3339","source_host":"server-node-01"}`, ssh, 6},
		} {
			t.Run(vector.ruleID, func(t *testing.T) {
				call := func(role, method, path string, body []byte, contentType, key string, status int, dest any) {
					t.Helper()
					reply := requestFor(t, role, method, path, body, contentType, key, method != "GET", status)
					if dest != nil {
						if err := json.Unmarshal(reply.Body.Bytes(), &struct {
							Data any `json:"data"`
						}{Data: dest}); err != nil {
							t.Fatal(reply.Body.String(), err)
						}
					}
				}
				fixture, err := os.ReadFile("../../../engine/testdata/rules/" + vector.ruleID + ".json")
				if err != nil {
					t.Fatal(err)
				}
				call("admin", "POST", "/rules", fixture, "application/json", "", 201, nil)
				call("admin", "POST", "/rules/"+vector.ruleID+"/publish",
					[]byte(`{"draft_revision":1,"row_version":0}`), "application/json", "", 201, nil)
				upload, contentType := uploadBody(t, vector.config, vector.input)
				var imported dataset.ImportResult
				call("admin", "POST", "/datasets", upload, contentType, "", 201, &imported)
				id := imported.Dataset.ID
				var tasks pagination.Page[analysis.Task]
				call("auditor", "GET", "/tasks?dataset_id="+id, nil, "", "", 200, &tasks)
				if len(tasks.Items) != 1 || tasks.Items[0].Origin != "automatic" {
					t.Fatalf("补录应触发一个自动任务: %+v", tasks)
				}
				waitTask := func(task analysis.Task) analysis.Task {
					t.Helper()
					end := time.Now().Add(15 * time.Second)
					for {
						call("auditor", "GET", "/tasks/"+task.ID, nil, "", "", 200, &task)
						if task.Status == "succeeded" {
							return task
						}
						if task.Status == "failed" || time.Now().After(end) {
							t.Fatalf("任务未完成: %+v", task)
						}
						time.Sleep(10 * time.Millisecond)
					}
				}
				task := waitTask(tasks.Items[0])
				var found pagination.Page[analysis.Alert]
				call("auditor", "GET", "/alerts?dataset_id="+id+"&rule_id="+vector.ruleID, nil, "", "", 200, &found)
				if len(found.Items) != 1 || found.Items[0].Finding.RuleVersion != 1 {
					t.Fatalf("应由已发布版本生成一条告警: %+v", found)
				}
				alert := found.Items[0]
				if vector.ruleID == "R-002" && alert.Finding.ActualDistinct != 20 {
					t.Fatalf("Distinct 应匹配 20 个不同路径: %+v", alert.Finding)
				}
				var evidence pagination.Page[analysis.Evidence]
				call("auditor", "GET", "/alerts/"+alert.ID+"/evidence", nil, "", "", 200, &evidence)
				if len(evidence.Items) != vector.evidenceCount {
					t.Fatalf("证据数量错误: %d", len(evidence.Items))
				}
				rawLines := strings.SplitAfter(vector.input, "\n")
				for i, item := range evidence.Items {
					stage := ""
					if vector.ruleID == "R-003" {
						stage = "start"
						if i == 5 {
							stage = "finish"
						}
					}
					if item.Ordinal != i+1 || item.Event.DatasetID != id || item.Event.Index != int64(i+1) || item.StageID != stage {
						t.Fatalf("证据顺序、归属或阶段错误: %+v", item)
					}
					var line struct {
						Text string `json:"text"`
					}
					call("auditor", "GET", fmt.Sprintf("/datasets/%s/lines/%d", id, i+1), nil, "", "", 200, &line)
					if line.Text != rawLines[i] {
						t.Fatalf("第 %d 条原文与合成输入不一致: %q", i+1, line.Text)
					}
				}
				var replay analysis.Task
				call("analyst", "POST", "/tasks/"+task.ID+"/rerun", []byte(`{}`), "application/json", "v02-replay-"+vector.ruleID, 202, &replay)
				replay = waitTask(replay)
				if replay.SnapshotHash != task.SnapshotHash || replay.NewAlerts != 0 || replay.ReusedAlerts != 1 {
					t.Fatalf("重跑应保留快照并复用原告警: %+v", replay)
				}
			})
		}
	})
}
