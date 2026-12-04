package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleUsers(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	collection := r.URL.Path == "/api/v1/users"
	session, status := businessSession(r, deps, result, true, r.Method != http.MethodGet)
	if status != 0 {
		return status
	}
	var err error
	status = http.StatusOK
	switch {
	case collection && r.Method == http.MethodGet:
		var limit, offset int
		limit, offset, err = pageQuery(r)
		if err == nil {
			result.Data, err = deps.Auth.Users(r.Context(), session.User.ID, limit, offset)
		}
	case collection && r.Method == http.MethodPost:
		var input auth.CreateUser
		err = readJSON(w, r, &input)
		if err == nil {
			result.Data, err = deps.Auth.CreateUser(r.Context(), session.User.ID, result.RequestID, input)
			status = http.StatusCreated
		}
	case !collection && r.Method == http.MethodPatch:
		id := strings.TrimPrefix(r.URL.Path, "/api/v1/users/")
		if id == "" || strings.Contains(id, "/") {
			return businessError(result, 404, "NOT_FOUND", "用户接口不存在")
		}
		var input auth.UpdateUser
		err = readJSON(w, r, &input)
		if err == nil {
			result.Data, err = deps.Auth.UpdateUser(r.Context(), session.User.ID, result.RequestID, id, input)
		}
	default:
		allow := "PATCH"
		if collection {
			allow = "GET, POST"
		}
		w.Header().Set("Allow", allow)
		return businessError(result, 405, "METHOD_NOT_ALLOWED", "请求方法不受支持")
	}
	if err != nil {
		return identityError(w, deps, result, err)
	}
	return status
}

func handleAudit(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	session, status := businessSession(r, deps, result, false, false)
	if status != 0 {
		return status
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		return businessError(result, 405, "METHOD_NOT_ALLOWED", "请求方法不受支持")
	}
	limit, offset, err := pageQuery(r, "actor_id", "action", "object_type", "object_id", "from_us", "to_us")
	q := r.URL.Query()
	f := auth.AuditFilter{Limit: limit, Offset: offset, ActorID: q.Get("actor_id"), Action: q.Get("action"), ObjectType: q.Get("object_type"), ObjectID: q.Get("object_id")}
	for _, key := range []string{"from_us", "to_us"} {
		if values, ok := q[key]; ok {
			n, parseErr := strconv.ParseInt(values[0], 10, 64)
			if parseErr != nil {
				err = auth.ErrInput
			}
			if key == "from_us" {
				f.FromUS = &n
			} else {
				f.ToUS = &n
			}
		}
	}
	if err == nil {
		result.Data, err = deps.Auth.AuditLogs(r.Context(), session.User.ID, f)
	}
	if err != nil {
		return identityError(w, deps, result, err)
	}
	return http.StatusOK
}

func identityError(w http.ResponseWriter, deps Dependencies, result *response, err error) int {
	switch {
	case errors.Is(err, auth.ErrInput):
		return businessError(result, 422, "INPUT_INVALID", err.Error())
	case errors.Is(err, auth.ErrRegistrationSettingsInput):
		return businessError(result, 422, "INPUT_INVALID", err.Error())
	case errors.Is(err, auth.ErrRegistrationSettingsConflict):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	case errors.Is(err, auth.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, auth.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", err.Error())
	case errors.Is(err, auth.ErrConflict):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	case errors.Is(err, auth.ErrLastAdmin):
		return businessError(result, 409, "LAST_ADMIN_REQUIRED", err.Error())
	case errors.Is(err, auth.ErrRateLimited):
		w.Header().Set("Retry-After", "5")
		return businessError(result, 429, "REQUEST_BUSY", "身份操作正在进行，请稍后重试")
	default:
		deps.Logger.Error("用户或审计操作失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 500, "IDENTITY_UNAVAILABLE", "请求失败，请稍后重试")
	}
}
