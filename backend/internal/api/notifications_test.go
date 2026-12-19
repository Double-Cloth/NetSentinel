package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/notify"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func TestNotificationsAPI(t *testing.T) {
	ctx := t.Context()
	store, err := repository.Open(ctx, filepath.Join(t.TempDir(), "notify.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const password = "synthetic-password"
	if err := auth.BootstrapAdmin(ctx, store.DB, "admin", password); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"analyst", "auditor"} {
		if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at)
			SELECT ?,?,password_hash,?,0 FROM users WHERE username='admin'`, role, role, role); err != nil {
			t.Fatal(err)
		}
	}
	identity, err := auth.NewService(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://netsentinel.example"
	service, err := notify.NewService(store.DB, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)), origin)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := New(Dependencies{Auth: identity, Notifications: service, PublicOrigin: origin, Logger: logger})
	type client struct{ token, csrf string }
	clients := map[string]client{}
	for _, role := range []string{"admin", "analyst", "auditor"} {
		session, token, err := identity.Login(ctx, role, password, "127.0.0.1", "", "notify-login")
		if err != nil {
			t.Fatal(err)
		}
		clients[role] = client{token, session.CSRFToken}
	}
	call := func(role, method, path, body, key string, csrf bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+notificationsPath+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		if c, ok := clients[role]; ok {
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: c.token})
			if csrf {
				r.Header.Set("X-CSRF-Token", c.csrf)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "synthetic-credential") {
			t.Fatalf("%s %s %s: %d，期望 %d；响应 %s", role, method, path, w.Code, want, w.Body)
		}
		return w
	}
	call("", "GET", "/deliveries", "", "", false, 401)
	const config = `{"revision":0,"enabled":true,"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/synthetic-credential","secret":"synthetic-credential"}`
	for _, role := range []string{"analyst", "auditor"} {
		call(role, "GET", "/config", "", "", false, 403)
		call(role, "PUT", "/config", config, "", true, 403)
		call(role, "POST", "/test", `{"revision":1}`, "test-notice", true, 403)
		call(role, "GET", "/deliveries", "", "", false, 200)
	}
	call("admin", "PUT", "/config", config, "", false, 403)
	call("admin", "GET", "/config?revision=1", "", "", false, 422)
	call("admin", "PUT", "/config?enabled=false", config, "", true, 422)
	call("admin", "PUT", "/config", config, "", true, 200)
	call("admin", "GET", "/config", "", "", false, 200)
	call("admin", "PUT", "/config", config, "", true, 409)
	call("admin", "POST", "/test", `{"revision":1}`, "", true, 422)
	decode := func(w *httptest.ResponseRecorder) notify.Delivery {
		t.Helper()
		var envelope struct{ Data notify.Delivery }
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Data
	}
	test := decode(call("admin", "POST", "/test", `{"revision":1}`, "test-notice", true, 202))
	repeated := decode(call("admin", "POST", "/test", `{"revision":1}`, "test-notice", true, 202))
	if test.ID == "" || repeated.ID != test.ID || test.AlertID != "" || test.Status != notify.Pending {
		t.Fatal(test, repeated)
	}
	call("admin", "POST", "/test", `{"revision":2}`, "test-notice", true, 409)
	if _, err := store.DB.Exec(`UPDATE notification_deliveries SET status='dead',next_at=NULL,attempts=5,
		cycle_attempts=5,error_code='TIMEOUT',row_version=11 WHERE id=?`, test.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`INSERT INTO notification_attempts VALUES(?,5,10,20,'TIMEOUT')`, test.ID); err != nil {
		t.Fatal(err)
	}
	path := "/deliveries/" + test.ID
	w := call("auditor", "GET", path+"/attempts", "", "", false, 200)
	if !bytes.Contains(w.Body.Bytes(), []byte(`"error_code":"TIMEOUT"`)) {
		t.Fatal(w.Body)
	}
	call("auditor", "GET", "/deliveries?status=dead", "", "", false, 200)
	const retry = `{"row_version":11,"reason":"remote_recovered"}`
	call("analyst", "POST", path+"/retry", retry, "retry-notice", true, 403)
	call("admin", "POST", path+"/retry", retry, "retry-notice", false, 403)
	retried := decode(call("admin", "POST", path+"/retry", retry, "retry-notice", true, 202))
	if retried.ID != test.ID || retried.Status != notify.Pending || retried.Attempts != 5 || retried.CycleAttempts != 0 || retried.RowVersion != 12 {
		t.Fatal(retried)
	}
	call("admin", "POST", path+"/retry", retry, "retry-notice", true, 202)
	call("admin", "POST", path+"/retry", retry, "retry-other", true, 409)
	var attempts, records int
	if err := store.DB.QueryRow(`SELECT count(*) FROM notification_attempts WHERE delivery_id=?`, test.ID).Scan(&attempts); err != nil || attempts != 1 {
		t.Fatal(attempts, err)
	}
	if err := store.DB.QueryRow(`SELECT count(*) FROM audit_logs WHERE action='notification.retry' AND json_extract(change_json,'$.reason')='remote_recovered'`).Scan(&records); err != nil || records != 1 {
		t.Fatal(records, err)
	}
}
