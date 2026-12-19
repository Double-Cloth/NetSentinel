package api

import (
	"errors"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

const (
	sessionCookie = "netsentinel_session"
	accountHeader = "X-NetSentinel-Account"
)

// 账号标识只用于选择 Cookie。即使浏览器还保留旧版 Cookie，也必须核对会话本人。
func selectedSession(r *http.Request, service *auth.Service) (auth.Session, *http.Cookie, error) {
	ids := r.Header.Values(accountHeader)
	name := sessionCookie
	if len(ids) > 0 {
		if len(ids) != 1 || ids[0] == "" {
			return auth.Session{}, nil, auth.ErrSession
		}
		name += "_" + ids[0]
	}
	cookies := r.CookiesNamed(name)
	if len(cookies) == 0 && len(ids) == 1 {
		cookies = r.CookiesNamed(sessionCookie)
	}
	if len(cookies) != 1 {
		return auth.Session{}, nil, auth.ErrSession
	}
	session, err := service.Current(r.Context(), cookies[0].Value)
	if err == nil && len(ids) == 1 && session.User.ID != ids[0] {
		return auth.Session{}, nil, auth.ErrSession
	}
	return session, cookies[0], err
}

// 只列出本次请求持有且仍有效的会话。列表不返回令牌和权限，切换时重新调用 me。
func browserAccounts(r *http.Request, service *auth.Service, username string) ([]auth.User, string, error) {
	var previous string
	var users []auth.User
	seen := make(map[string]bool)
	for _, c := range r.Cookies() {
		if c.Name != sessionCookie && !strings.HasPrefix(c.Name, sessionCookie+"_") {
			continue
		}
		session, err := service.Current(r.Context(), c.Value)
		if errors.Is(err, auth.ErrSession) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		user := session.User
		if !seen[user.ID] && (c.Name == sessionCookie || c.Name == sessionCookie+"_"+user.ID) {
			users = append(users, user)
			seen[user.ID] = true
			if user.Username == username {
				previous = c.Value
			}
		}
	}
	return users, previous, nil
}

func handleAuth(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	fail := func(status int, code, message string) int {
		result.Error = &APIError{Code: code, Message: message}
		return status
	}
	me := r.URL.Path == "/api/v1/auth/me"
	accounts := r.URL.Path == "/api/v1/auth/accounts"
	login := r.URL.Path == "/api/v1/auth/login"
	method := http.MethodPost
	if me || accounts {
		method = http.MethodGet
	}
	if r.Method != method {
		return methodNotAllowed(w, result, method)
	}
	if deps.Auth == nil {
		return fail(http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	origin := expectedOrigin(r, deps.PublicOrigin)
	if method == http.MethodPost && !validOrigin(r, origin) {
		return fail(http.StatusForbidden, "ORIGIN_DENIED", "请求来源不受信任")
	}
	cookie := &http.Cookie{
		Name: sessionCookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: strings.HasPrefix(origin, "https://"),
	}
	var err error
	if accounts {
		users, _, err := browserAccounts(r, deps.Auth, "")
		if err != nil {
			return fail(503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
		}
		if len(users) == 0 {
			return fail(401, "AUTH_REQUIRED", "请先登录")
		}
		result.Data = users
		return http.StatusOK
	} else if login {
		var input struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if contentType != "application/json" {
			return fail(http.StatusUnsupportedMediaType, "CONTENT_TYPE_INVALID", "请使用 JSON 请求")
		}
		raw, readErr := readJSONBody(w, r, 4096)
		if readErr != nil || decodeObject(raw, &input) != nil {
			return fail(http.StatusUnprocessableEntity, "INPUT_INVALID", "请输入用户名和密码")
		}
		ids := r.Header.Values(accountHeader)
		var token string
		if len(ids) == 0 {
			if current, err := r.Cookie(sessionCookie); err == nil {
				token = current.Value
			}
		} else {
			if len(ids) != 1 || ids[0] != "new" {
				return fail(422, "INPUT_INVALID", "登录模式无效")
			}
			users, previous, err := browserAccounts(r, deps.Auth, input.Username)
			if err != nil {
				return fail(503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
			}
			// 重新登录只轮换同一账号的会话，不撤销其他标签页的账号。
			token = previous
			if token == "" && len(users) >= 8 {
				return fail(409, "ACCOUNT_LIMIT", "已登录 8 个账号，请先退出一个账号")
			}
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		var session auth.Session
		session, cookie.Value, err = deps.Auth.Login(r.Context(), input.Username, input.Password, ip, token, result.RequestID)
		if err == nil {
			if len(ids) != 0 {
				cookie.Name = sessionCookie + "_" + session.User.ID
			}
			cookie.MaxAge = int(auth.SessionLifetime.Seconds())
			http.SetCookie(w, cookie)
			result.Data = session
			return http.StatusOK
		}
	} else {
		var session auth.Session
		var selected *http.Cookie
		session, selected, err = selectedSession(r, deps.Auth)
		if err == nil {
			if me {
				result.Data = session
				return http.StatusOK
			}
			if !validCSRF(r, session.CSRFToken) {
				return fail(http.StatusForbidden, "CSRF_INVALID", "会话验证失败，请刷新后重试")
			}
			err = deps.Auth.Logout(r.Context(), session.User, selected.Value, result.RequestID)
			if err == nil {
				cookie.Name = selected.Name
				cookie.MaxAge = -1
				http.SetCookie(w, cookie)
				return http.StatusNoContent
			}
		}
	}
	switch {
	case errors.Is(err, auth.ErrCredentials):
		return fail(http.StatusUnauthorized, "INVALID_CREDENTIALS", err.Error())
	case errors.Is(err, auth.ErrSession):
		return fail(http.StatusUnauthorized, "AUTH_REQUIRED", err.Error())
	case errors.Is(err, auth.ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		return fail(http.StatusTooManyRequests, "LOGIN_RATE_LIMITED", err.Error())
	default:
		deps.Logger.Error("认证操作失败", "request_id", result.RequestID, "error", err)
		return fail(http.StatusInternalServerError, "AUTH_UNAVAILABLE", "认证请求失败，请稍后重试")
	}
}

func expectedOrigin(r *http.Request, configured string) string {
	if configured != "" {
		return configured
	}
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if !strings.EqualFold(host, "localhost") && !ip.IsLoopback() {
		return ""
	}
	if r.TLS != nil {
		return "https://" + r.Host
	}
	return "http://" + r.Host
}
