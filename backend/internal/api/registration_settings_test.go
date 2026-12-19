package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func TestRegistrationSettingsAndSelectedRoles(t *testing.T) {
	store, identity := newAdminIdentity(t, t.TempDir())
	const password = testPassword
	const origin = testOrigin
	handler := New(Dependencies{Auth: identity, PublicOrigin: origin})
	request := identityRequests(t, handler)
	var admin struct {
		Data auth.Session `json:"data"`
	}
	login := request("POST", "/auth/login", `{"username":"admin","password":"`+password+`"}`, origin, "", nil, 200)
	if err := json.Unmarshal(login.Body.Bytes(), &admin); err != nil {
		t.Fatal(err)
	}
	adminCookie := login.Result().Cookies()[0]
	request("GET", "/registration-settings", "", "", "", nil, 401)
	settings := request("GET", "/registration-settings", "", "", "", adminCookie, 200)
	if !strings.Contains(settings.Body.String(), `"require_approval":true`) {
		t.Fatal("审核应默认开启")
	}
	create := request("POST", "/users", `{"username":"auditor","password":"`+password+`","role":"auditor"}`, origin, admin.Data.CSRFToken, adminCookie, 201)
	if !strings.Contains(create.Body.String(), `"role":"auditor"`) {
		t.Fatal("测试账号创建失败")
	}
	auditorLogin := request("POST", "/auth/login", `{"username":"auditor","password":"`+password+`"}`, origin, "", nil, 200)
	var auditor struct {
		Data auth.Session `json:"data"`
	}
	if err := json.Unmarshal(auditorLogin.Body.Bytes(), &auditor); err != nil {
		t.Fatal(err)
	}
	auditorCookie := auditorLogin.Result().Cookies()[0]
	request("GET", "/registration-settings", "", "", "", auditorCookie, 403)
	request("PATCH", "/registration-settings", `{"require_approval":false,"row_version":1}`, origin, auditor.Data.CSRFToken, auditorCookie, 403)
	request("PATCH", "/registration-settings", `{"require_approval":false,"row_version":1}`, origin, "", adminCookie, 403)
	request("PATCH", "/registration-settings", `{"require_approval":false,"row_version":1}`, "https://other.example", admin.Data.CSRFToken, adminCookie, 403)
	request("PATCH", "/registration-settings", `{"row_version":1}`, origin, admin.Data.CSRFToken, adminCookie, 422)
	request("PATCH", "/registration-settings", `{"require_approval":false,"row_version":2}`, origin, admin.Data.CSRFToken, adminCookie, 409)
	register := func(username, role string, want int) {
		t.Helper()
		tokenResponse := request("GET", "/auth/registration-token", "", "", "", nil, 200)
		var token struct {
			Data struct {
				CSRFToken string `json:"csrf_token"`
			} `json:"data"`
		}
		if err := json.Unmarshal(tokenResponse.Body.Bytes(), &token); err != nil {
			t.Fatal(err)
		}
		request("POST", "/auth/register", `{"username":"`+username+`","password":"`+password+`","role":"`+role+`"}`, origin, token.Data.CSRFToken, tokenResponse.Result().Cookies()[0], want)
	}
	register("pending_analyst", "analyst", 202)
	request("POST", "/auth/login", `{"username":"pending_analyst","password":"`+password+`"}`, origin, "", nil, 401)
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_registration_settings_audit BEFORE INSERT ON audit_logs WHEN NEW.action='registration_settings.update' BEGIN SELECT RAISE(ABORT,'synthetic fault'); END`); err != nil {
		t.Fatal(err)
	}
	request("PATCH", "/registration-settings", `{"require_approval":false,"row_version":1}`, origin, admin.Data.CSRFToken, adminCookie, 500)
	request("GET", "/registration-settings", "", "", "", adminCookie, 200)
	var approval, version int
	if err := store.DB.QueryRow(`SELECT require_approval,row_version FROM registration_settings WHERE id=1`).Scan(&approval, &version); err != nil || approval != 1 || version != 1 {
		t.Fatal("审计失败后设置应回滚", err)
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_registration_settings_audit`); err != nil {
		t.Fatal(err)
	}
	request("PATCH", "/registration-settings", `{"require_approval":false,"row_version":1}`, origin, admin.Data.CSRFToken, adminCookie, 200)
	request("POST", "/auth/login", `{"username":"pending_analyst","password":"`+password+`"}`, origin, "", nil, 401)
	register("active_analyst", "analyst", 201)
	register("active_auditor", "auditor", 201)
	register("forbidden_admin", "admin", 422)
	for _, item := range []struct{ username, role string }{{"active_analyst", "analyst"}, {"active_auditor", "auditor"}} {
		w := request("POST", "/auth/login", `{"username":"`+item.username+`","password":"`+password+`"}`, origin, "", nil, 200)
		if !strings.Contains(w.Body.String(), `"role":"`+item.role+`"`) {
			t.Fatal("自助注册角色不符")
		}
	}
	var pendingID string
	if err := store.DB.QueryRow(`SELECT id FROM users WHERE username='pending_analyst' AND role='analyst' AND enabled=0 AND registration_pending=1`).Scan(&pendingID); err != nil {
		t.Fatal("审核开关关闭不应追溯启用旧申请", err)
	}
	request("PATCH", "/users/"+pendingID, `{"role":"admin","enabled":true,"row_version":1}`, origin, admin.Data.CSRFToken, adminCookie, 422)
	request("PATCH", "/users/"+pendingID, `{"role":"analyst","enabled":true,"row_version":1}`, origin, admin.Data.CSRFToken, adminCookie, 200)
	request("POST", "/auth/login", `{"username":"pending_analyst","password":"`+password+`"}`, origin, "", nil, 200)
	request("PATCH", "/registration-settings", `{"require_approval":true,"row_version":2}`, origin, admin.Data.CSRFToken, adminCookie, 200)
	register("pending_auditor", "auditor", 202)
	var logs int
	if err := store.DB.QueryRow(`SELECT count(*) FROM audit_logs WHERE action='registration_settings.update' AND object_id='global'`).Scan(&logs); err != nil || logs != 2 {
		t.Fatal("审核开关变更应留两次审计", err)
	}
}
