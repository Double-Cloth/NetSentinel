package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
)

const sourcesPath = "/api/v1/log-sources"

func handleCollection(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	const get, post, patch = http.MethodGet, http.MethodPost, http.MethodPatch
	resource := strings.TrimPrefix(r.URL.Path, sourcesPath)
	parts := strings.Split(strings.TrimPrefix(resource, "/"), "/")
	path, expected := "", ""
	switch {
	case resource == "":
		path, expected = "sources", "GET, POST"
	case len(parts) == 1 && parts[0] == "connection-options":
		path, expected = "connection-options", "GET"
	case len(parts) == 1 && parts[0] == "options":
		path, expected = "options", "GET"
	case len(parts) == 1 && parts[0] != "":
		path, expected = "source", "GET, PATCH, DELETE"
	case len(parts) == 2 && parts[0] != "" && (parts[1] == "test" || parts[1] == "retry"):
		path, expected = parts[1], "POST"
	case len(parts) == 2 && parts[0] != "" && parts[1] == "attempts":
		path, expected = "attempts", "GET"
	case len(parts) == 3 && parts[0] != "" && parts[1] == "attempts" && parts[2] != "":
		path, expected = "attempt", "GET"
	}
	write := r.Method == post || r.Method == patch || r.Method == http.MethodDelete
	permission := "sources.read"
	switch {
	case path == "test" || path == "retry":
		permission = "sources." + path
	case r.Method == http.MethodDelete:
		permission = "sources.delete"
	case write || path == "options" || path == "connection-options":
		permission = "sources.manage"
	}
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}
	if path == "" {
		return collectionError(result, collection.ErrNotFound)
	}
	if !strings.Contains(", "+expected+", ", ", "+r.Method+", ") {
		return methodNotAllowed(w, result, expected)
	}
	if r.URL.RawQuery != "" && (write || (path != "sources" && path != "attempts")) {
		return collectionError(result, auth.ErrInput)
	}
	svc := deps.Collection
	if svc == nil {
		return businessError(result, 503, "COLLECTION_UNAVAILABLE", "日志采集服务暂不可用")
	}
	key := idempotencyKey(r)
	ctx := r.Context()
	var err error
	status = http.StatusOK
	switch {
	case path == "connection-options":
		result.Data = svc.ConnectionOptions()
	case path == "options":
		result.Data, err = svc.Options(ctx)
	case path == "sources" && r.Method == get:
		var q listQuery
		q, err = parseList(r, 25, "order", "q", "health", "format")
		order := q.Get("order")
		if order != "" && order != "attention" {
			err = auth.ErrInput
		}
		if err == nil {
			result.Data, err = svc.List(ctx, q.limit, q.offset, collection.SourceFilter{Attention: order == "attention", Search: q.Get("q"), Health: q.Get("health"), Format: q.Get("format")})
		}
	case path == "sources" && r.Method == post:
		var input struct {
			collection.Input
			Ref string `json:"source_ref"`
		}
		if err = readJSON(w, r, &input); err == nil {
			result.Data, err = svc.Create(ctx, input.Ref, input.Input, session.User.ID, result.RequestID, key)
			status = http.StatusCreated
		}
	case path == "source" && r.Method == get && session.User.Role == auth.Admin:
		result.Data, err = svc.GetManaged(ctx, parts[0])
	case path == "source" && r.Method == get:
		result.Data, err = svc.Get(ctx, parts[0])
	case path == "source" && r.Method == patch:
		var input struct {
			collection.Input
			Ref     string `json:"source_ref"`
			Version int64  `json:"row_version"`
		}
		if err = readJSON(w, r, &input); err == nil {
			result.Data, err = svc.Update(ctx, parts[0], input.Ref, input.Input, input.Version, session.User.ID, result.RequestID)
		}
	case path == "source" && r.Method == http.MethodDelete:
		var input struct {
			Version int64 `json:"row_version"`
		}
		if err = readJSON(w, r, &input); err == nil {
			if err = svc.Delete(ctx, parts[0], input.Version, session.User.ID, result.RequestID); err == nil {
				result.Data = map[string]bool{"deleted": true}
			}
		}
	case path == "test" || path == "retry":
		var input struct {
			Version int64 `json:"row_version"`
		}
		if err = readJSON(w, r, &input); err == nil {
			result.Data, err = svc.Submit(ctx, parts[0], path, input.Version, session.User.ID, result.RequestID, key)
			status = http.StatusAccepted
		}
	case path == "attempts":
		var q listQuery
		q, err = parseList(r, 25, "kind", "status", "from_us", "to_us")
		if err == nil {
			result.Data, err = svc.Attempts(ctx, parts[0], q.limit, q.offset, collection.AttemptFilter{Kind: q.Get("kind"), Status: q.Get("status"), From: q.from, To: q.to})
		}
	case path == "attempt":
		result.Data, err = svc.Attempt(ctx, parts[0], parts[2], session.User.Role == auth.Admin)
	}
	if err != nil {
		status = collectionError(result, err)
		if status >= 500 {
			deps.Logger.Error("日志源操作失败", "request_id", result.RequestID, "error", err)
		}
	}
	return status
}

func collectionError(result *response, err error) int {
	var input *collection.InputError
	switch {
	case errors.As(err, &input):
		status := businessError(result, 422, "SOURCE_CONFIG_INVALID", err.Error())
		result.Error.Details = []FieldError{{Path: input.Path, Message: err.Error()}}
		return status
	case errors.Is(err, auth.ErrInput):
		return businessError(result, 422, "INPUT_INVALID", "请求参数无效")
	case errors.Is(err, collection.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", err.Error())
	case errors.Is(err, collection.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, collection.ErrVersion):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	case errors.Is(err, collection.ErrReplace):
		return businessError(result, 409, "SOURCE_REPLACE_REQUIRED", err.Error())
	case errors.Is(err, collection.ErrBusy):
		return businessError(result, 409, "SOURCE_BUSY", err.Error())
	case errors.Is(err, collection.ErrPending):
		return businessError(result, 409, "SOURCE_PENDING", err.Error())
	case errors.Is(err, collection.ErrDisabled):
		return businessError(result, 409, "SOURCE_DISABLED", err.Error())
	case errors.Is(err, collection.ErrBound):
		return businessError(result, 409, "SOURCE_ALREADY_BOUND", err.Error())
	case errors.Is(err, collection.ErrIdempotency):
		return businessError(result, 409, "IDEMPOTENCY_CONFLICT", err.Error())
	default:
		return businessError(result, 500, "COLLECTION_UNAVAILABLE", "日志源请求失败，请稍后重试")
	}
}
