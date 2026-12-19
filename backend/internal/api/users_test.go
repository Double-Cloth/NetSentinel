package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func TestUserAdministrationAndAudit(t *testing.T) {
	ctx := context.Background()
	store, err := repository.Open(ctx, filepath.Join(t.TempDir(), "users.db"))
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
	identity, err := auth.NewService(store.DB)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "https://netsentinel.example"
	changes := repository.NewChanges()
	handler := New(Dependencies{Auth: identity, PublicOrigin: origin, Changes: changes})
	type client struct {
		cookie  *http.Cookie
		session auth.Session
	}
	request := func(c client, method, path, body, source, csrf string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, origin+"/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if source != "" {
			r.Header.Set("Origin", source)
		}
		if csrf != "" {
			r.Header.Set("X-CSRF-Token", csrf)
		}
		if c.cookie != nil {
			r.AddCookie(c.cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != expected {
			t.Fatalf("%s %s: %d，期望 %d: %s", method, path, w.Code, expected, w.Body)
		}
		if strings.Contains(w.Body.String(), password) || strings.Contains(w.Body.String(), "password_hash") {
			t.Fatal("响应泄露密码")
		}
		return w
	}
	login := func(username string) client {
		t.Helper()
		w := request(client{}, "POST", "/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, username, password), origin, "", 200)
		var envelope struct {
			Data auth.Session `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return client{cookie: w.Result().Cookies()[0], session: envelope.Data}
	}
	admin := login("admin")
	write := func(c client, method, path, body string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		return request(c, method, path, body, origin, c.session.CSRFToken, expected)
	}
	read := func(c client, path string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		return request(c, "GET", path, "", "", "", expected)
	}
	read(client{}, "/changes", 401)
	for _, query := range []string{"since=a&since=b", "extra=a", "since="} {
		read(admin, "/changes?"+query, 422)
	}
	cursor := func(w *httptest.ResponseRecorder) string {
		var envelope struct{ Data struct{ Revision string } }
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil || envelope.Data.Revision == "" {
			t.Fatal("缺少变更标识", err)
		}
		return envelope.Data.Revision
	}
	watchCtx, stop := context.WithCancel(ctx)
	defer stop()
	_, initial := changes.Snapshot()
	go store.WatchChanges(watchCtx, changes)
	// 等待首次采样完成，随后独立写入以验证唤醒。
	select {
	case <-initial:
	case <-time.After(3 * time.Second):
		t.Fatal("首次采样超时")
	}
	first := cursor(read(admin, "/changes", 200))
	if _, err := store.DB.Exec("UPDATE users SET username=username WHERE username='admin'"); err != nil {
		t.Fatal(err)
	}
	if next := cursor(read(admin, "/changes?since="+first, 200)); next == first {
		t.Fatal("写入未唤醒查询")
	}
	stop()
	decodeUser := func(w *httptest.ResponseRecorder) auth.ManagedUser {
		t.Helper()
		var envelope struct {
			Data auth.ManagedUser `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
			t.Fatal(err)
		}
		return envelope.Data
	}
	read(client{}, "/users", 401)
	read(client{}, "/audit-logs", 401)
	create := `{"username":"analyst","password":"` + password + `","role":"analyst"}`
	request(admin, "POST", "/users", create, origin, "wrong", 403)
	request(admin, "POST", "/users", create, "https://other.example", admin.session.CSRFToken, 403)
	write(admin, "POST", "/users", `{"username":"bad","password":"short","role":"admin"}`, 422)
	write(admin, "POST", "/users", `{"username":"bad","password":"`+password+`","role":"system"}`, 422)
	write(admin, "POST", "/users", `{"username":"bad","password":"`+password+`","role":"admin","extra":true}`, 422)
	user := decodeUser(write(admin, "POST", "/users", create, 201))
	write(admin, "POST", "/users", create, 409)
	write(admin, "POST", "/users", `{"username":"auditor","password":"`+password+`","role":"auditor"}`, 201)
	analyst, auditor := login("analyst"), login("auditor")
	for _, c := range []client{analyst, auditor} {
		read(c, "/users", 403)
		write(c, "POST", "/users", create, 403)
		write(c, "PATCH", "/users/"+user.ID, `{"row_version":1,"role":"admin"}`, 403)
		read(c, "/audit-logs", 200)
		write(c, "POST", "/datasets", "{}", 403)
	}
	read(admin, "/users?limit=1&offset=0", 200)
	read(admin, "/users?limit=0", 422)
	read(admin, "/audit-logs?from_us=2&to_us=1", 422)
	read(admin, "/audit-logs?unexpected=1", 422)
	read(admin, "/audit-logs?limit=1&limit=2", 422)
	write(admin, "PATCH", "/users/"+user.ID, `{"row_version":2,"enabled":false}`, 409)
	write(admin, "PATCH", "/users/missing", `{"row_version":1,"enabled":false}`, 404)
	write(admin, "PATCH", "/users/"+admin.session.User.ID, `{"row_version":1,"enabled":false}`, 409)
	write(admin, "PATCH", "/users/"+admin.session.User.ID, `{"row_version":1,"role":"auditor"}`, 409)
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_user_audit BEFORE INSERT ON audit_logs WHEN NEW.action='users.update' BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`); err != nil {
		t.Fatal(err)
	}
	write(admin, "PATCH", "/users/"+user.ID, `{"row_version":1,"enabled":false}`, 500)
	read(analyst, "/auth/me", 200)
	var version int
	if err := store.DB.QueryRow("SELECT row_version FROM users WHERE id=?", user.ID).Scan(&version); err != nil || version != 1 {
		t.Fatal("审计失败后用户变更应回滚", err)
	}
	if _, err := store.DB.Exec("DROP TRIGGER reject_user_audit"); err != nil {
		t.Fatal(err)
	}
	write(admin, "PATCH", "/users/"+user.ID, `{"row_version":1,"enabled":false}`, 200)
	read(analyst, "/auth/me", 401)
	request(client{}, "POST", "/auth/login", `{"username":"analyst","password":"`+password+`"}`, origin, "", 401)
	write(admin, "PATCH", "/users/"+user.ID, `{"row_version":2,"enabled":true}`, 200)
	analyst = login("analyst")
	write(admin, "PATCH", "/users/"+user.ID, `{"row_version":3,"role":"auditor"}`, 200)
	read(analyst, "/auth/me", 401)
	analyst = login("analyst")
	write(admin, "PATCH", "/users/"+user.ID, `{"row_version":4,"password":"another-synthetic-password"}`, 200)
	read(analyst, "/auth/me", 401)
	request(client{}, "POST", "/auth/login", `{"username":"analyst","password":"`+password+`"}`, origin, "", 401)
	request(client{}, "POST", "/auth/login", `{"username":"analyst","password":"another-synthetic-password"}`, origin, "", 200)
	w := read(auditor, "/audit-logs?action=users.update&object_id="+user.ID, 200)
	var logs struct {
		Data pagination.Page[auth.AuditEntry] `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &logs); err != nil || len(logs.Data.Items) != 4 {
		t.Fatalf("审计应只包含四次成功修改: %s", w.Body)
	}
	for _, log := range logs.Data.Items {
		if log.RequestID == "" || log.ActorID != admin.session.User.ID {
			t.Fatal("缺少审计追溯")
		}
	}
	if strings.Contains(w.Body.String(), "another-synthetic-password") {
		t.Fatal("审计不得含凭据")
	}
	second := decodeUser(write(admin, "POST", "/users", `{"username":"second_admin","password":"`+password+`","role":"admin"}`, 201))
	// 两个管理员同时停用自己，最多一个成功，至少保留一个启用的管理员。
	var wg sync.WaitGroup
	errors := make(chan error, 2)
	for _, id := range []string{admin.session.User.ID, second.ID} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			disabled := false
			_, err := identity.UpdateUser(ctx, id, "concurrent", id, auth.UpdateUser{Enabled: &disabled, RowVersion: 1})
			errors <- err
		}()
	}
	wg.Wait()
	close(errors)
	success := 0
	for err := range errors {
		if err == nil {
			success++
		} else if err != auth.ErrLastAdmin {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatal("并发停用只能有一个成功")
	}
	var admins int
	if err := store.DB.QueryRow("SELECT count(*) FROM users WHERE role='admin' AND enabled=1").Scan(&admins); err != nil || admins != 1 {
		t.Fatal("最后管理员保护失败", err)
	}
}
