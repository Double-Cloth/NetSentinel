package api

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func businessError(result *response, status int, code, message string) int {
	result.Data = nil
	result.Error = &APIError{Code: code, Message: message}
	return status
}

func businessSession(r *http.Request, deps Dependencies, result *response, adminOnly, write bool) (auth.Session, int) {
	if deps.Auth == nil {
		return auth.Session{}, businessError(result, 503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	var token string
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		token = cookie.Value
	}
	session, err := deps.Auth.Current(r.Context(), token)
	if errors.Is(err, auth.ErrSession) {
		return session, businessError(result, 401, "AUTH_REQUIRED", "会话已失效，请重新登录")
	}
	if err != nil {
		return session, businessError(result, 503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	if !session.User.Role.Valid() || (adminOnly && session.User.Role != auth.Admin) {
		return session, businessError(result, 403, "PERMISSION_DENIED", "当前角色无权执行此操作")
	}
	if write {
		origin := expectedOrigin(r, deps.PublicOrigin)
		if origin == "" || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") != origin {
			return session, businessError(result, 403, "ORIGIN_DENIED", "请求来源不受信任")
		}
		if len(r.Header.Values("X-CSRF-Token")) != 1 || !hmac.Equal([]byte(session.CSRFToken), []byte(r.Header.Get("X-CSRF-Token"))) {
			return session, businessError(result, 403, "CSRF_INVALID", "会话验证失败，请刷新后重试")
		}
	}
	return session, 0
}

func readJSON(w http.ResponseWriter, r *http.Request, input any) error {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" {
		return auth.ErrInput
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil {
		return auth.ErrInput
	}
	if decoder.Decode(new(any)) != io.EOF {
		return auth.ErrInput
	}
	return nil
}

func pageQuery(r *http.Request, extras ...string) (int, int, error) {
	allowed := map[string]bool{"limit": true, "offset": true}
	for _, key := range extras {
		allowed[key] = true
	}
	for key, values := range r.URL.Query() {
		if !allowed[key] || len(values) != 1 {
			return 0, 0, auth.ErrInput
		}
	}
	limit, offset := 25, 0
	var err error
	if values, ok := r.URL.Query()["limit"]; ok {
		limit, err = strconv.Atoi(values[0])
		if err != nil {
			return 0, 0, auth.ErrInput
		}
	}
	if values, ok := r.URL.Query()["offset"]; ok {
		offset, err = strconv.Atoi(values[0])
		if err != nil {
			return 0, 0, auth.ErrInput
		}
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 1000000 {
		return 0, 0, auth.ErrInput
	}
	return limit, offset, nil
}
