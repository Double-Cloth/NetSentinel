package api

import (
	"crypto/hmac"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
)

func businessError(result *response, status int, code, message string) int {
	result.Data = nil
	result.Error = &APIError{Code: code, Message: message}
	return status
}

func businessSession(r *http.Request, deps Dependencies, result *response, permission string, write bool) (auth.Session, int) {
	if deps.Auth == nil {
		return auth.Session{}, businessError(result, 503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	session, _, err := selectedSession(r, deps.Auth)
	if errors.Is(err, auth.ErrSession) {
		return session, businessError(result, 401, "AUTH_REQUIRED", "会话已失效，请重新登录")
	}
	if err != nil {
		return session, businessError(result, 503, "AUTH_UNAVAILABLE", "认证服务暂不可用")
	}
	if !slices.Contains(session.Permissions, permission) {
		return session, businessError(result, 403, "PERMISSION_DENIED", "当前角色无权执行此操作")
	}
	if write {
		origin := expectedOrigin(r, deps.PublicOrigin)
		if !validOrigin(r, origin) {
			return session, businessError(result, 403, "ORIGIN_DENIED", "请求来源不受信任")
		}
		if !validCSRF(r, session.CSRFToken) {
			return session, businessError(result, 403, "CSRF_INVALID", "会话验证失败，请刷新后重试")
		}
	}
	return session, 0
}

func validOrigin(r *http.Request, origin string) bool {
	return origin != "" && len(r.Header.Values("Origin")) == 1 && r.Header.Get("Origin") == origin
}

func validCSRF(r *http.Request, token string) bool {
	return token != "" && len(r.Header.Values("X-CSRF-Token")) == 1 && hmac.Equal([]byte(token), []byte(r.Header.Get("X-CSRF-Token")))
}

func readJSON(w http.ResponseWriter, r *http.Request, input any) error {
	return readJSONLimit(w, r, input, 8192)
}

func readJSONLimit(w http.ResponseWriter, r *http.Request, input any, limit int64) error {
	raw, err := readJSONBody(w, r, limit)
	if err != nil {
		return err
	}
	return decodeObject(raw, input)
}

func readJSONBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, error) {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || kind != "application/json" || len(r.Header.Values("Content-Type")) != 1 {
		return nil, auth.ErrInput
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil, auth.ErrInput
	}
	return raw, nil
}

// 所有命令都要求一个 JSON 对象。拒绝 null、重复字段及不符合契约的字段名。
func decodeObject(raw []byte, input any) error {
	if jsontext.Value(raw).Kind() != '{' || json.Unmarshal(raw, input, json.RejectUnknownMembers(true)) != nil {
		return auth.ErrInput
	}
	return nil
}

type listQuery struct {
	url.Values
	limit, offset int
	from, to      *int64
}

func pageQuery(r *http.Request) (int, int, error) {
	q, err := parseList(r, 25)
	return q.limit, q.offset, err
}

// 使用 ParseQuery 显式处理非法转义，避免忽略损坏的筛选条件而返回更大的结果集。
func uniqueQuery(raw string) (url.Values, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return nil, auth.ErrInput
	}
	for key, entries := range values {
		if len(entries) != 1 || !utf8.ValidString(key) || !utf8.ValidString(entries[0]) || strings.ContainsAny(entries[0], "\x00\r\n") {
			return nil, auth.ErrInput
		}
	}
	return values, nil
}

func parseList(r *http.Request, defaultLimit int, extras ...string) (listQuery, error) {
	values, err := uniqueQuery(r.URL.RawQuery)
	if err != nil {
		return listQuery{}, err
	}
	q := listQuery{Values: values, limit: defaultLimit}
	for key, entries := range values {
		switch key {
		case "q":
			if !slices.Contains(extras, key) || len(entries[0]) > 256 {
				return listQuery{}, auth.ErrInput
			}
			values.Set(key, strings.TrimSpace(entries[0]))
		case "limit":
			q.limit, err = strconv.Atoi(entries[0])
		case "offset":
			q.offset, err = strconv.Atoi(entries[0])
		default:
			if !slices.Contains(extras, key) {
				return listQuery{}, auth.ErrInput
			}
			if key == "from_us" || key == "to_us" {
				var n int64
				n, err = strconv.ParseInt(entries[0], 10, 64)
				if key == "from_us" {
					q.from = &n
				} else {
					q.to = &n
				}
			}
		}
		if err != nil {
			return listQuery{}, auth.ErrInput
		}
	}
	if !pagination.Valid(q.limit, q.offset) || (q.from != nil && q.to != nil && *q.from > *q.to) {
		return listQuery{}, auth.ErrInput
	}
	return q, nil
}

func methodNotAllowed(w http.ResponseWriter, result *response, allow string) int {
	w.Header().Set("Allow", allow)
	return businessError(result, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "请求方法不受支持")
}

// 不接受重复头。长度、字符集和重放摘要继续由业务服务按各自契约检查。
func idempotencyKey(r *http.Request) string {
	values := r.Header.Values("Idempotency-Key")
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

// 名称仅用于列表展示，允许置空以恢复默认显示。
func readDisplayName(w http.ResponseWriter, r *http.Request) (string, int64, error) {
	var input struct {
		Name    *string `json:"display_name"`
		Version *int64  `json:"row_version"`
	}
	if r.URL.RawQuery != "" || readJSON(w, r, &input) != nil || input.Name == nil || input.Version == nil || *input.Version < 0 || len([]rune(*input.Name)) > 80 || strings.ContainsAny(*input.Name, "\x00\r\n") {
		return "", 0, auth.ErrInput
	}
	return strings.TrimSpace(*input.Name), *input.Version, nil
}
