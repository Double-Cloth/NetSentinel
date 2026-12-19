package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

const (
	testPassword = "synthetic-password"
	testOrigin   = "https://netsentinel.example"
)

func newAPIStore(t *testing.T, dir string) *repository.Store {
	t.Helper()
	store, err := repository.Open(t.Context(), filepath.Join(dir, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return store
}

func newAdminIdentity(t *testing.T, dir string) (*repository.Store, *auth.Service) {
	t.Helper()
	store := newAPIStore(t, dir)
	if err := auth.BootstrapAdmin(t.Context(), store.DB, "admin", testPassword); err != nil {
		t.Fatal(err)
	}
	identity, err := auth.NewService(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	return store, identity
}

func identityRequests(t *testing.T, handler http.Handler) func(method, path, body, source, csrf string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
	t.Helper()
	return func(method, path, body, source, csrf string, cookie *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, testOrigin+"/api/v1"+path, strings.NewReader(body))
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
		if strings.Contains(w.Body.String(), testPassword) || strings.Contains(w.Body.String(), "password_hash") {
			t.Fatal("响应泄露密码")
		}
		if w.Code != want {
			t.Fatalf("%s %s: %d，期望 %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
}

func TestSessionLifecycle(t *testing.T) {
	store, identity := newAdminIdentity(t, t.TempDir())
	const correct = testPassword
	if err := auth.BootstrapAdmin(t.Context(), store.DB, "another_admin", correct); err == nil {
		t.Fatal("重复初始化应失败")
	}
	const origin = testOrigin
	handler := New(Dependencies{Auth: identity, PublicOrigin: origin})
	call := identityRequests(t, handler)
	request := func(method, path, source, body, csrf string, cookie *http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		return call(method, "/auth/"+path, body, source, csrf, cookie, status)
	}
	const credentials = `{"username":"admin","password":"` + correct + `"}`
	request("GET", "me", "", "", "", nil, 401)
	request("POST", "login", "https://other.example", credentials, "", nil, 403)
	request("POST", "login", "", credentials, "", nil, 403)
	bad := request("POST", "login", origin, `{"username":"admin","password":"wrong"}`, "", nil, 401)
	unknown := request("POST", "login", origin, `{"username":"unknown","password":"wrong"}`, "", nil, 401)
	var a, b response
	if json.Unmarshal(bad.Body.Bytes(), &a) != nil || json.Unmarshal(unknown.Body.Bytes(), &b) != nil ||
		a.Error == nil || b.Error == nil || !reflect.DeepEqual(a.Error, b.Error) {
		t.Fatal("未知用户与错误密码应返回相同错误")
	}
	login := request("POST", "login", origin, credentials, "", nil, 200)
	cookies := login.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatal("会话 Cookie 属性不符")
	}
	cookie := cookies[0]
	var stored string
	if err := store.DB.QueryRow("SELECT token_hash FROM sessions").Scan(&stored); err != nil || stored == cookie.Value || len(stored) != 64 {
		t.Fatal("会话表应仅保存 SHA-256 摘要")
	}
	me := request("GET", "me", "", "", "", cookie, 200)
	var payload struct {
		Data auth.Session `json:"data"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &payload); err != nil || payload.Data.User.Role != auth.Admin || payload.Data.CSRFToken == "" {
		t.Fatal("当前会话数据不符")
	}
	request("POST", "logout", origin, "", "wrong", cookie, 403)
	request("POST", "logout", "https://other.example", "", payload.Data.CSRFToken, cookie, 403)
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_logout BEFORE INSERT ON audit_logs
		WHEN NEW.action = 'auth.logout' BEGIN SELECT RAISE(ABORT, 'test fault'); END`); err != nil {
		t.Fatal(err)
	}
	request("POST", "logout", origin, "", payload.Data.CSRFToken, cookie, 500)
	request("GET", "me", "", "", "", cookie, 200)
	if _, err := store.DB.Exec("DROP TRIGGER reject_logout"); err != nil {
		t.Fatal(err)
	}
	logout := request("POST", "logout", origin, "", payload.Data.CSRFToken, cookie, 204)
	if logout.Body.Len() != 0 || len(logout.Result().Cookies()) != 1 || logout.Result().Cookies()[0].MaxAge != -1 {
		t.Fatal("注销应清除 Cookie 并返回空正文")
	}
	request("GET", "me", "", "", "", cookie, 401)
	var count int
	if err := store.DB.QueryRow("SELECT count(*) FROM audit_logs").Scan(&count); err != nil || count != 3 {
		t.Fatalf("应保存初始化、登录及注销审计，实际 %d 条，错误 %v", count, err)
	}
}

func TestBrowserAccounts(t *testing.T) {
	store, service := newAdminIdentity(t, t.TempDir())
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at)
	SELECT 'reader','reader',password_hash,'auditor',0 FROM users WHERE username='admin'`); err != nil {
		t.Fatal(err)
	}
	const origin = testOrigin
	handler := New(Dependencies{Auth: service, PublicOrigin: origin})
	var cookies []*http.Cookie
	request := func(path, id, body, csrf string, status int) *httptest.ResponseRecorder {
		t.Helper()
		method := "GET"
		if body != "" || path == "/auth/logout" {
			method = "POST"
		}
		r := httptest.NewRequest(method, origin+"/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		if id != "" {
			r.Header[http.CanonicalHeaderKey(accountHeader)] = strings.Split(id, ",")
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		for _, c := range cookies {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d，期望 %d", method, path, w.Code, status)
		}
		return w
	}
	login := func(mode, name string) auth.Session {
		t.Helper()
		w := request("/auth/login", mode, `{"username":"`+name+`","password":"synthetic-password"}`, "", 200)
		var envelope struct {
			Data auth.Session `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		c := w.Result().Cookies()[0]
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 28800 {
			t.Fatal("会话 Cookie 属性错误")
		}
		cookies = append(cookies, c)
		return envelope.Data
	}
	request("/auth/accounts", "", "", "", 401)
	admin := login("new", "admin")
	reader := login("new", "reader")
	if cookies[0].Name == cookies[1].Name {
		t.Fatal("登录覆盖了其他账号")
	}
	list := request("/auth/accounts", "", "", "", 200).Body.String()
	if strings.Contains(list, "csrf_token") || strings.Contains(list, cookies[0].Value) || !strings.Contains(list, "reader") || !strings.Contains(list, "admin") {
		t.Fatal("会话清单不正确")
	}
	request("/auth/me", "", "", "", 401)
	request("/auth/me", "missing", "", "", 401)
	request("/auth/me", "reader,reader", "", "", 401)
	request("/users", admin.User.ID, "", "", 200)
	request("/users", "reader", "", "", 403)
	request("/auth/logout", "reader", "", admin.CSRFToken, 403)
	request("/auth/login", "new", `{"username":"reader","password":"wrong"}`, "", 401)
	request("/auth/me", "reader", "", "", 200)
	out := request("/auth/logout", "reader", "", reader.CSRFToken, 204).Result().Cookies()
	if len(out) != 1 || out[0].Name != cookies[1].Name || out[0].MaxAge != -1 {
		t.Fatal("退出未清除当前 Cookie")
	}
	request("/auth/me", "reader", "", "", 401)
	request("/auth/me", admin.User.ID, "", "", 200)
	if strings.Contains(request("/auth/accounts", "", "", "", 200).Body.String(), "reader") {
		t.Fatal("已退出账号仍可见")
	}
	cookies[1].Value = cookies[0].Value
	request("/auth/me", "reader", "", "", 401)
	cookies = cookies[:1]
	login("", "reader")
	request("/auth/me", "reader", "", "", 200)
	request("/auth/me", "unknown", "", "", 401)
	login("new", "reader")
	request("/auth/me", "", "", "", 401)
	request("/auth/me", "reader", "", "", 200)
	request("/auth/me", admin.User.ID, "", "", 200)
}
