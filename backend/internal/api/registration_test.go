package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func TestRegistrationApprovalAndFailure(t *testing.T) {
	ctx := context.Background()
	store, err := repository.Open(ctx, filepath.Join(t.TempDir(), "registration.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	identity, err := auth.NewService(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://netsentinel.example"
	const password = "synthetic-password"
	handler := New(Dependencies{Auth: identity, PublicOrigin: origin})
	request := func(method, path, body, source, csrf string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if source != "" {
			r.Header.Set("Origin", source)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: %d，期望 %d: %s", method, path, w.Code, want, w.Body)
		}
		if strings.Contains(w.Body.String(), password) || strings.Contains(w.Body.String(), "password_hash") {
			t.Fatal("响应泄露密码")
		}
		return w
	}
	tokenResponse := request("GET", "/auth/registration-token", "", "", "", nil, 200)
	var tokenBody struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(tokenResponse.Body.Bytes(), &tokenBody); err != nil {
		t.Fatal(err)
	}
	csrf := tokenBody.Data.CSRFToken
	cookie := tokenResponse.Result().Cookies()[0]
	if csrf == "" || cookie.Value != csrf || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("注册令牌或 Cookie 属性无效")
	}
	register := `{"username":"visitor","password":"` + password + `","role":"auditor"}`
	request("POST", "/auth/register", register, origin, csrf, cookie, 503)
	if err := auth.BootstrapAdmin(ctx, store.DB, "admin", password); err != nil {
		t.Fatal(err)
	}
	request("POST", "/auth/register", register, "", csrf, cookie, 403)
	request("POST", "/auth/register", register, "https://other.example", csrf, cookie, 403)
	request("POST", "/auth/register", register, origin, "bad", cookie, 403)
	request("POST", "/auth/register", register, origin, csrf, nil, 403)
	request("POST", "/auth/register", register, origin, "tampered", &http.Cookie{Name: registrationCookie, Value: "tampered"}, 403)
	request("POST", "/auth/register", `{"username":"visitor","password":"short","role":"auditor"}`, origin, csrf, cookie, 422)
	request("POST", "/auth/register", `{"username":"visitor","password":"`+password+`"}`, origin, csrf, cookie, 422)
	request("POST", "/auth/register", `{"username":"visitor","password":"`+password+`","role":"admin"}`, origin, csrf, cookie, 422)
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_registration_audit BEFORE INSERT ON audit_logs WHEN NEW.action='users.register' BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`); err != nil {
		t.Fatal(err)
	}
	request("POST", "/auth/register", register, origin, csrf, cookie, 503)
	var count int
	if err := store.DB.QueryRow(`SELECT count(*) FROM users WHERE username='visitor'`).Scan(&count); err != nil || count != 0 {
		t.Fatal("审计失败后账号应回滚", err)
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_registration_audit`); err != nil {
		t.Fatal(err)
	}
	request("POST", "/auth/register", register, origin, csrf, cookie, 202)
	request("POST", "/auth/register", register, origin, csrf, cookie, 409)
	request("POST", "/auth/login", `{"username":"visitor","password":"`+password+`"}`, origin, "", nil, 401)
	var userID, role string
	var enabled, pending, version int
	if err := store.DB.QueryRow(`SELECT id,role,enabled,registration_pending,row_version FROM users WHERE username='visitor'`).Scan(&userID, &role, &enabled, &pending, &version); err != nil || role != "auditor" || enabled != 0 || pending != 1 || version != 1 {
		t.Fatalf("申请状态错误: %s %d %d %d %v", role, enabled, pending, version, err)
	}
	login := request("POST", "/auth/login", `{"username":"admin","password":"`+password+`"}`, origin, "", nil, 200)
	var sessionBody struct {
		Data auth.Session `json:"data"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &sessionBody); err != nil {
		t.Fatal(err)
	}
	adminCookie := login.Result().Cookies()[0]
	list := request("GET", "/users", "", "", "", adminCookie, 200)
	if !strings.Contains(list.Body.String(), `"registration_pending":true`) {
		t.Fatal("管理员列表未显示待审核申请")
	}
	request("PATCH", "/users/"+userID, `{"role":"admin","enabled":true,"row_version":1}`, origin, sessionBody.Data.CSRFToken, adminCookie, 422)
	request("PATCH", "/users/"+userID, `{"enabled":true,"row_version":2}`, origin, sessionBody.Data.CSRFToken, adminCookie, 409)
	request("PATCH", "/users/"+userID, `{"enabled":true,"row_version":1}`, origin, sessionBody.Data.CSRFToken, adminCookie, 200)
	request("POST", "/auth/login", `{"username":"visitor","password":"`+password+`"}`, origin, "", nil, 200)
	if err := store.DB.QueryRow(`SELECT enabled,registration_pending FROM users WHERE id=?`, userID).Scan(&enabled, &pending); err != nil || enabled != 1 || pending != 0 {
		t.Fatal("审核启用状态未保存", err)
	}
	if err := store.DB.QueryRow(`SELECT count(*) FROM audit_logs WHERE action IN ('users.register','users.update') AND object_id=?`, userID).Scan(&count); err != nil || count != 2 {
		t.Fatal("注册和审核应各有审计", err)
	}
}

func TestRegistrationRateLimit(t *testing.T) {
	ctx := context.Background()
	store, err := repository.Open(ctx, filepath.Join(t.TempDir(), "rate.db"))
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
	const origin = "https://netsentinel.example"
	handler := New(Dependencies{Auth: identity, PublicOrigin: origin})
	token, err := identity.RegistrationToken()
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 6; n++ {
		r := httptest.NewRequest("POST", origin+"/api/v1/auth/register", strings.NewReader(fmt.Sprintf(`{"username":"visitor%d","password":"synthetic-password","role":"analyst"}`, n)))
		r.RemoteAddr = "192.0.2.1:1234"
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", token)
		r.AddCookie(&http.Cookie{Name: registrationCookie, Value: token})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		want := 202
		if n == 5 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("第 %d 次申请: %d，期望 %d", n+1, w.Code, want)
		}
	}
}
