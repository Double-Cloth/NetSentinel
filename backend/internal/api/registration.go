package api

import (
	"crypto/hmac"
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
		w.Header().Set("Allow", method)
		return businessError(result, 405, "METHOD_NOT_ALLOWED", "请求方法不受支持")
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
	if len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin {
		return businessError(result, 403, "ORIGIN_DENIED", "请求来源不受信任")
	}
	cookie, err := r.Cookie(registrationCookie)
	if err != nil || len(r.Header.Values("X-CSRF-Token")) != 1 || !hmac.Equal([]byte(cookie.Value), []byte(r.Header.Get("X-CSRF-Token"))) || !deps.Auth.ValidRegistrationToken(cookie.Value) {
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
