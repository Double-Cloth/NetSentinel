package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/notify"
)

const notificationsPath = "/api/v1/notifications"

func handleNotifications(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	path := strings.TrimPrefix(r.URL.Path, notificationsPath+"/")
	parts := strings.Split(path, "/")
	permission := "notifications.read"
	if path == "config" || path == "test" {
		permission = "notifications.manage"
	} else if len(parts) == 3 && parts[0] == "deliveries" && parts[2] == "retry" {
		permission = "notifications.retry"
	}
	write := r.Method != http.MethodGet
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}
	if r.URL.RawQuery != "" && (write || path == "config") {
		return businessError(result, 422, "NOTIFICATION_INPUT_INVALID", "此操作不接受查询参数")
	}
	svc := deps.Notifications
	if svc == nil {
		return businessError(result, 503, "NOTIFICATION_UNAVAILABLE", "通知服务暂不可用")
	}
	ctx := r.Context()
	key := idempotencyKey(r)
	var err error
	status = 200
	switch {
	case path == "config":
		switch r.Method {
		case http.MethodGet:
			result.Data, err = svc.Config(ctx)
		case http.MethodPut:
			var input notify.ConfigUpdate
			if err = readJSON(w, r, &input); err == nil {
				result.Data, err = svc.UpdateConfig(ctx, session.User.ID, result.RequestID, input)
			}
		default:
			return methodNotAllowed(w, result, "GET, PUT")
		}
	case path == "test":
		if r.Method != http.MethodPost {
			return methodNotAllowed(w, result, http.MethodPost)
		}
		var input struct {
			Revision int64 `json:"revision"`
		}
		if err = readJSON(w, r, &input); err == nil {
			result.Data, err = svc.TestDelivery(ctx, session.User.ID, result.RequestID, key, input.Revision)
			status = 202
		}
	case path == "deliveries":
		if r.Method != http.MethodGet {
			return methodNotAllowed(w, result, http.MethodGet)
		}
		var q listQuery
		if q, err = parseList(r, 25, "status", "alert_id"); err == nil {
			result.Data, err = svc.Deliveries(ctx, notify.State(q.Get("status")), q.Get("alert_id"), q.limit, q.offset)
		}
	case len(parts) == 3 && parts[0] == "deliveries" && parts[1] != "" && parts[2] == "attempts":
		if r.Method != http.MethodGet {
			return methodNotAllowed(w, result, http.MethodGet)
		}
		var limit, offset int
		if limit, offset, err = pageQuery(r); err == nil {
			result.Data, err = svc.Attempts(ctx, parts[1], limit, offset)
		}
	case len(parts) == 3 && parts[0] == "deliveries" && parts[1] != "" && parts[2] == "retry":
		if r.Method != http.MethodPost {
			return methodNotAllowed(w, result, http.MethodPost)
		}
		var input notify.RetryInput
		if err = readJSON(w, r, &input); err == nil {
			result.Data, err = svc.Retry(ctx, session.User.ID, result.RequestID, key, parts[1], input)
			status = 202
		}
	default:
		return businessError(result, 404, "NOT_FOUND", "通知接口不存在")
	}
	switch {
	case err == nil:
		return status
	case errors.Is(err, notify.ErrInput), errors.Is(err, auth.ErrInput):
		return businessError(result, 422, "NOTIFICATION_INPUT_INVALID", "通知参数或幂等键无效")
	case errors.Is(err, notify.ErrConflict):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	case errors.Is(err, notify.ErrDisabled):
		return businessError(result, 409, "NOTIFICATION_DISABLED", err.Error())
	case errors.Is(err, notify.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, notify.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", err.Error())
	case errors.Is(err, notify.ErrUnavailable):
		return businessError(result, 503, "NOTIFICATION_UNAVAILABLE", err.Error())
	default:
		deps.Logger.Error("通知操作失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 500, "NOTIFICATION_UNAVAILABLE", "通知操作失败，请稍后重试")
	}
}
