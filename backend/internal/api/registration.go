package api

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

const registrationCookie = "netsentinel_registration"

func handleRegistration(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	tokenRequest := r.URL.Path == "/api/v1/auth/registration-token"
	method := http.MethodPost
	if tokenRequest {
		method = http.MethodGet
	}
	if r.Method != method {
		return methodNotAllowed(w, result, method)
	}
	if deps.Auth == nil {
		return businessError(result, 503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	origin := expectedOrigin(r, deps.PublicOrigin)
	if origin == "" {
		return businessError(result, 403, "ORIGIN_DENIED", "请求来源不受信任")
	}
	if tokenRequest {
		token, err := deps.Auth.RegistrationToken()
		if err != nil {
			deps.Logger.Error("注册令牌生成失败", "request_id", result.RequestID, "error", err)
			return businessError(result, 503, "REGISTRATION_UNAVAILABLE", "暂不能申请账号，请稍后重试")
		}
		http.SetCookie(w, &http.Cookie{Name: registrationCookie, Value: token, Path: "/api/v1/auth/register", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: strings.HasPrefix(origin, "https://"), MaxAge: int((15 * time.Minute).Seconds())})
		result.Data = map[string]string{"csrf_token": token}
		return 200
	}
	if !validOrigin(r, origin) {
		return businessError(result, 403, "ORIGIN_DENIED", "请求来源不受信任")
	}
	cookie, err := r.Cookie(registrationCookie)
	if err != nil || !validCSRF(r, cookie.Value) || !deps.Auth.ValidRegistrationToken(cookie.Value) {
		return businessError(result, 403, "CSRF_INVALID", "注册验证已失效，请重试")
	}
	var input struct {
		Username string    `json:"username"`
		Password string    `json:"password"`
		Role     auth.Role `json:"role"`
	}
	if err := readJSON(w, r, &input); err != nil {
		return businessError(result, 422, "INPUT_INVALID", "用户名或密码格式无效")
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	registration, err := deps.Auth.Register(r.Context(), input.Username, input.Password, input.Role, ip, result.RequestID)
	switch {
	case err == nil:
		result.Data = registration
		if registration.Status == "active" {
			return http.StatusCreated
		}
		return http.StatusAccepted
	case errors.Is(err, auth.ErrInput):
		return businessError(result, 422, "INPUT_INVALID", "用户名、密码或角色无效；仅可申请审计者或安全分析员")
	case errors.Is(err, auth.ErrConflict):
		return businessError(result, 409, "USERNAME_TAKEN", "用户名已被使用，请更换后重试")
	case errors.Is(err, auth.ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		return businessError(result, 429, "REGISTRATION_RATE_LIMITED", "申请过于频繁，请稍后重试")
	case errors.Is(err, auth.ErrRegistrationUnavailable):
		return businessError(result, 503, "REGISTRATION_UNAVAILABLE", err.Error())
	default:
		deps.Logger.Error("账号申请失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 503, "REGISTRATION_UNAVAILABLE", "申请失败，请稍后重试")
	}
}

func handleRegistrationSettings(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	if r.Method != http.MethodGet && r.Method != http.MethodPatch {
		return methodNotAllowed(w, result, "GET, PATCH")
	}
	session, status := businessSession(r, deps, result, "users.manage", r.Method == http.MethodPatch)
	if status != 0 {
		return status
	}
	if r.URL.RawQuery != "" {
		return identityError(w, deps, result, auth.ErrInput)
	}
	if r.Method == http.MethodGet {
		settings, err := deps.Auth.GetRegistrationSettings(r.Context(), session.User.ID)
		if err != nil {
			return identityError(w, deps, result, err)
		}
		result.Data = settings
		return http.StatusOK
	}
	var input auth.RegistrationSettingsUpdate
	if err := readJSON(w, r, &input); err != nil {
		return businessError(result, 422, "INPUT_INVALID", "注册审核设置格式无效")
	}
	settings, err := deps.Auth.SetRegistrationSettings(r.Context(), session.User.ID, result.RequestID, input)
	if err != nil {
		return identityError(w, deps, result, err)
	}
	result.Data = settings
	return http.StatusOK
}
