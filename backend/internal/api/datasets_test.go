package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func uploadBody(t *testing.T, config, raw string) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("config", config); err != nil {
		t.Fatal(err)
	}
	file, err := w.CreateFormFile("file", "../../untrusted.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(file, raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), w.FormDataContentType()
}

func TestDatasetAuthenticationPublicationAndQueries(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	store, err := repository.Open(ctx, filepath.Join(dir, "test.db"))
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
	session, token, err := identity.Login(ctx, "admin", "synthetic-password", "127.0.0.1", "", "test-login")
	if err != nil {
		t.Fatal(err)
	}
	datasets, err := dataset.NewService(store.DB, dir)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://netsentinel.example"
	handler := New(Dependencies{Auth: identity, Datasets: datasets, PublicOrigin: origin, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	request := func(method, path, source, csrf string, cookie bool, body []byte, contentType string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/api/v1/datasets"+path, bytes.NewReader(body))
		if cookie {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
		}
		if source != "" {
			r.Header.Set("Origin", source)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		r.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("%s %s: %d，期望 %d，%s", method, path, rec.Code, want, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), dir) || strings.Contains(rec.Body.String(), "storage_name") {
			t.Fatal("响应泄漏内部路径")
		}
		return rec
	}
	const config = `{"format":"ssh_rfc3339","source_host":"lab"}`
	const raw = "2026-11-13T12:00:00Z lab sshd[1]: Failed password for root from 192.0.2.10 port 2222 ssh2\ninvalid\n"
	body, contentType := uploadBody(t, config, raw)
	request("GET", "", "", "", false, nil, "", 401)
	request("POST", "", origin, session.CSRFToken, false, body, contentType, 401)
	request("POST", "", "", session.CSRFToken, true, body, contentType, 403)
	request("POST", "", "https://other.example", session.CSRFToken, true, body, contentType, 403)
	request("POST", "", origin, "wrong", true, body, contentType, 403)
	invalid, media := uploadBody(t, `{"format":"ssh_rfc3339","source_host":""}`, raw)
	failed := request("POST", "", origin, session.CSRFToken, true, invalid, media, 422)
	if !strings.Contains(failed.Body.String(), `"path":"/source_host"`) {
		t.Fatalf("缺少补录字段定位：%s", failed.Body)
	}
	request("GET", "?log_source_id=%ff", "", "", true, nil, "", 422)
	created := request("POST", "", origin, session.CSRFToken, true, body, contentType, 201)
	var payload struct {
		Data dataset.ImportResult `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	id := payload.Data.Dataset.ID
	if id == "" || payload.Data.Dataset.ValidLines != 1 || payload.Data.Dataset.ErrorLines != 1 {
		t.Fatal("实际解析统计错误")
	}
	request("POST", "", origin, session.CSRFToken, true, body, contentType, 200)
	for _, path := range []string{"", "/" + id, "/" + id + "/events?src_ip=192.0.2.10&username=root&from_us=0", "/" + id + "/lines?classification=error", "/" + id + "/lines/1"} {
		request("GET", path, "", "", true, nil, "", 200)
	}
	for _, path := range []string{"?limit=0", "?limit=101", "?offset=-1", "?source=unknown", "?limit=1&limit=2", "/" + id + "/events?from_us=100&to_us=0", "/" + id + "/lines/0", "?unknown=1"} {
		request("GET", path, "", "", true, nil, "", 422)
	}
	request("GET", "/missing", "", "", true, nil, "", 404)
	request("GET", "/"+id+"/lines/99", "", "", true, nil, "", 404)
	request("DELETE", "/"+id+"/events", origin, session.CSRFToken, true, nil, "", 405)
	request("DELETE", "/"+id, origin, "", true, nil, "", 403)
	request("DELETE", "/missing", origin, session.CSRFToken, true, nil, "", 404)
	for range 2 {
		request("DELETE", "/"+id, origin, session.CSRFToken, true, nil, "", 200)
	}
	var count int
	if err := store.DB.QueryRow(`SELECT count(*) FROM audit_logs WHERE action='dataset.delete' AND object_id=?`, id).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if strings.Contains(request("GET", "", "", "", true, nil, "", 200).Body.String(), id) || !strings.Contains(request("GET", "/"+id, "", "", true, nil, "", 200).Body.String(), `"deleted":true`) {
		t.Fatal("删除后应移出列表并标记历史详情")
	}
	request("POST", "", origin, session.CSRFToken, true, body, contentType, 409)
	request("POST", "", origin, session.CSRFToken, true, []byte("broken"), "application/json", 422)
	for _, bad := range []string{`{"format":"ssh_rfc3164","source_host":"lab"}`, `{"format":"ssh_rfc3339","source_host":"lab","unexpected":true}`} {
		b, ct := uploadBody(t, bad, raw)
		request("POST", "", origin, session.CSRFToken, true, b, ct, 422)
	}
	oversize, ct := uploadBody(t, config, strings.Repeat("x", dataset.MaxBytes+1))
	request("POST", "", origin, session.CSRFToken, true, oversize, ct, 413)
	const purge = "/purge"
	const mediaJSON = "application/json"
	request("GET", purge, "", "", false, nil, "", 401)
	request("GET", purge+"?limit=3", "", "", true, nil, "", 422)
	request("DELETE", purge, origin, session.CSRFToken, true, nil, "", 405)
	preview := request("GET", purge, "", "", true, nil, "", 200)
	var scope struct {
		Data dataset.PurgeScope `json:"data"`
	}
	if err := json.Unmarshal(preview.Body.Bytes(), &scope); err != nil || scope.Data.Datasets != 1 || scope.Data.Lines != 2 {
		t.Fatal(scope, err)
	}
	command := []byte(`{"revision":"` + scope.Data.Revision + `","confirmation":"清除全部日志"}`)
	request("POST", purge, origin, session.CSRFToken, false, command, mediaJSON, 401)
	request("POST", purge, origin, "", true, command, mediaJSON, 403)
	request("POST", purge, "https://other.example", session.CSRFToken, true, command, mediaJSON, 403)
	request("POST", purge+"?source=ssh", origin, session.CSRFToken, true, command, mediaJSON, 422)
	request("POST", purge, origin, session.CSRFToken, true, bytes.ReplaceAll(command, []byte("清除全部日志"), []byte("清除")), mediaJSON, 422)
	for _, role := range []auth.Role{auth.Analyst, auth.Auditor} {
		if _, err := store.DB.Exec(`UPDATE users SET role = ? WHERE id = ?`, role, session.User.ID); err != nil {
			t.Fatal(err)
		}
		request("DELETE", "/"+id, origin, session.CSRFToken, true, nil, "", 403)
		request("GET", purge, "", "", true, nil, "", 403)
		request("POST", purge, origin, session.CSRFToken, true, command, mediaJSON, 403)
		request("POST", "", origin, session.CSRFToken, true, body, contentType, 403)
		request("GET", "/"+id+"/lines/1", "", "", true, nil, "", 200)
	}
	if _, err := store.DB.Exec(`UPDATE users SET role='admin' WHERE id=?`, session.User.ID); err != nil {
		t.Fatal(err)
	}
	request("POST", purge, origin, session.CSRFToken, true, command, mediaJSON, 200)
	request("GET", "/"+id+"/lines/1", "", "", true, nil, "", 404)
	request("POST", "", origin, session.CSRFToken, true, body, contentType, 201)
	request("POST", purge, origin, session.CSRFToken, true, command, mediaJSON, 409)
	if _, err := store.DB.Exec(`UPDATE users SET enabled = 0 WHERE id = ?`, session.User.ID); err != nil {
		t.Fatal(err)
	}
	request("GET", "", "", "", true, nil, "", 401)
}

func TestUploadRejectsDuplicatePartsAndTruncation(t *testing.T) {
	for _, names := range [][]string{{"config", "config", "file"}, {"config", "file", "extra"}, {"file"}, {"config"}} {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		for _, name := range names {
			if err := w.WriteField(name, "{}"); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/", &body)
		r.Header.Set("Content-Type", w.FormDataContentType())
		if _, _, err := readUpload(httptest.NewRecorder(), r); err == nil {
			t.Fatal("无效 multipart 应拒绝", names)
		}
	}
	body, contentType := uploadBody(t, `{}`, "data")
	r := httptest.NewRequest("POST", "/", bytes.NewReader(body[:len(body)-10]))
	r.Header.Set("Content-Type", contentType)
	if _, _, err := readUpload(httptest.NewRecorder(), r); err == nil {
		t.Fatal("截断上传应拒绝")
	}
}
