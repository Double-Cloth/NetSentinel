package api

import (
	"errors"
	"net/http"
	"slices"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleAlertActions(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response, parts []string) int {
	assignees := len(parts) == 2
	write := r.Method != http.MethodGet
	permission := "alerts.read"
	switch {
	case assignees || parts[2] == "assign":
		permission = "alerts.assign"
	case write && parts[2] == "claim":
		permission = "alerts.claim"
	case write:
		permission = "alerts.act"
	}
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}
	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	var err error
	if assignees || (!write && parts[2] == "actions") {
		if r.Method != http.MethodGet {
			return methodNotAllowed(w, result, http.MethodGet)
		}
		var limit, offset int
		limit, offset, err = pageQuery(r)
		if err == nil {
			if assignees {
				result.Data, err = deps.Analysis.AlertAssignees(r.Context(), session.User.ID, limit, offset)
			} else {
				result.Data, err = deps.Analysis.AlertActions(r.Context(), parts[1], limit, offset)
			}
		}
	} else {
		if r.Method != http.MethodPost {
			allow := "POST"
			if parts[2] == "actions" {
				allow = "GET, POST"
			}
			return methodNotAllowed(w, result, allow)
		}
		if r.URL.RawQuery != "" {
			return alertActionResult(deps, result, auth.ErrInput)
		}
		key := idempotencyKey(r)
		if key == "" {
			return businessError(result, 422, "IDEMPOTENCY_KEY_REQUIRED", "请提供唯一 Idempotency-Key")
		}
		var input analysis.Disposition
		switch parts[2] {
		case "claim":
			var body struct {
				RowVersion *int64 `json:"row_version"`
			}
			err = readJSON(w, r, &body)
			input.Action = "claim"
			if body.RowVersion != nil {
				input.RowVersion = *body.RowVersion
			}
		case "assign":
			var body struct {
				RowVersion *int64 `json:"row_version"`
				AssigneeID string `json:"assignee_id"`
				Reason     string `json:"reason"`
			}
			err = readJSON(w, r, &body)
			input.Action, input.AssigneeID, input.Reason = "assign", body.AssigneeID, body.Reason
			if body.RowVersion != nil {
				input.RowVersion = *body.RowVersion
			}
		case "actions":
			var body struct {
				RowVersion *int64 `json:"row_version"`
				Action     string `json:"action"`
				Reason     string `json:"reason"`
			}
			err = readJSON(w, r, &body)
			input.Action, input.Reason = body.Action, body.Reason
			if !slices.Contains([]string{"comment", "close", "false_positive"}, body.Action) {
				err = analysis.ErrAlertInput
			}
			if body.RowVersion != nil {
				input.RowVersion = *body.RowVersion
			}
		}
		if err == nil {
			result.Data, err = deps.Analysis.ActOnAlert(r.Context(), session.User.ID, result.RequestID, key, parts[1], input)
		}
	}
	return alertActionResult(deps, result, err)
}

func alertActionResult(deps Dependencies, result *response, err error) int {
	switch {
	case err == nil:
		return http.StatusOK
	case errors.Is(err, auth.ErrInput), errors.Is(err, analysis.ErrAlertInput), errors.Is(err, analysis.ErrAssignee):
		return businessError(result, 422, "ALERT_ACTION_INVALID", "请求格式、动作、版本、负责人或理由无效。除认领外，理由须为 1 至 2000 字符")
	case errors.Is(err, analysis.ErrAlertPermission):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, analysis.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", "告警不存在")
	case errors.Is(err, analysis.ErrAlertVersion):
		return businessError(result, 409, "ALERT_VERSION_CONFLICT", err.Error())
	case errors.Is(err, analysis.ErrAlertState):
		return businessError(result, 409, "ALERT_STATE_CONFLICT", err.Error())
	case errors.Is(err, analysis.ErrAlertKey):
		return businessError(result, 409, "IDEMPOTENCY_CONFLICT", err.Error())
	default:
		deps.Logger.Error("告警处置失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 500, "ALERT_ACTION_UNAVAILABLE", "告警处置失败，请保留输入后重试")
	}
}
