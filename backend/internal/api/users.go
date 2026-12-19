package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleUsers(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	collection := r.URL.Path == "/api/v1/users"
	session, status := businessSession(r, deps, result, "users.manage", r.Method != http.MethodGet)
	if status != 0 {
		return status
	}
	if r.Method != http.MethodGet && r.URL.RawQuery != "" {
		return identityError(w, deps, result, auth.ErrInput)
	}
	var err error
	status = http.StatusOK
	switch {
	case collection && r.Method == http.MethodGet:
		var q listQuery
		q, err = parseList(r, 25, "q", "role", "status")
		if err == nil {
			result.Data, err = deps.Auth.Users(r.Context(), session.User.ID, q.limit, q.offset, q.Get("q"), auth.Role(q.Get("role")), q.Get("status"))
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
		return methodNotAllowed(w, result, allow)
	}
	if err != nil {
		return identityError(w, deps, result, err)
	}
	return status
}

func handleAudit(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	session, status := businessSession(r, deps, result, "audit.read", false)
	if status != 0 {
		return status
	}
	if r.Method != http.MethodGet {
		return methodNotAllowed(w, result, "GET")
	}
	q, err := parseList(r, 25, "actor_id", "action", "object_type", "object_id", "from_us", "to_us")
	f := auth.AuditFilter{Limit: q.limit, Offset: q.offset, FromUS: q.from, ToUS: q.to, ActorID: q.Get("actor_id"), Action: q.Get("action"), ObjectType: q.Get("object_type"), ObjectID: q.Get("object_id")}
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
