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
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func TestAnalysisAPIRealWorkerAndPermissions(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := repository.Open(ctx, filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := auth.BootstrapAdmin(ctx, store.DB, "admin", "synthetic-password"); err != nil {
		t.Fatal(err)
	}
	identity, err := auth.NewService(store.DB)
	if err != nil {
		t.Fatal(err)
	}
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
		session, token, err := identity.Login(ctx, role, "synthetic-password", "127.0.0.1", "", "login")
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
	const origin = "https://netsentinel.example"
	collector, err := collection.NewService(store.DB, datasets, "")
	if err != nil {
		t.Fatal(err)
	}
	handler := New(Dependencies{Auth: identity, Analysis: service, Datasets: datasets, Collection: collector, PublicOrigin: origin, Logger: logger})
	request := func(role, method, path string, body []byte, contentType, key string, csrf bool, want int) *httptest.ResponseRecorder {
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
	write("auditor", "/log-sources", `{}`, "source-denied", 403)
	request("admin", "POST", "/log-sources", []byte(`{}`), "application/json", "source-denied", false, 403)
	write("admin", "/log-sources", `{"source_ref":"unknown","address":"192.0.2.1"}`, "source-invalid", 422)
	write("admin", "/log-sources", `{"source_ref":"unknown","name":"host","format":"ssh_rfc3339","interval_seconds":30}`, "source-missing", 422)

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
	write("admin", "/rules", `{}`, "unsupported-key", 501)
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
		Data auth.Page[analysis.Alert] `json:"data"`
	}
	w := read("auditor", "/alerts?src_ip=192.0.2.10&rule_id=R-001&severity=medium", 200)
	if err := json.Unmarshal(w.Body.Bytes(), &alerts); err != nil || len(alerts.Data.Items) != 1 {
		t.Fatal("真实告警缺失", w.Body, err)
	}
	alert := alerts.Data.Items[0]
	read("analyst", "/alerts/"+alert.ID, 200)
	read("auditor", "/alerts/"+alert.ID+"/evidence?limit=2", 200)
	read("auditor", "/tasks/"+manual.ID+"/alerts", 200)
	read("auditor", "/alerts?from_us=2&to_us=1", 422)
	read("auditor", "/tasks?limit=1&limit=2", 422)
	read("auditor", "/alerts?unknown=1", 422)
	read("auditor", "/tasks?status=unknown", 422)
	read("auditor", "/tasks?src_ip=192.0.2.10", 422)
	read("auditor", "/alerts?severity=unknown", 422)
	read("auditor", "/alerts/"+alert.ID+"?status=open", 422)
	read("auditor", "/alerts/"+alert.ID+"/evidence?severity=medium", 422)
	read("auditor", "/tasks/missing", 404)
	read("auditor", "/rules/R-001/versions/1", 200)
}
