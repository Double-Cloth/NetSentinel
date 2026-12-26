package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/Double-Cloth/NetSentinel/backend/internal/agent"
)

func handleInvestigations(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response, parts []string) int {
	write := r.Method == http.MethodPost
	permission := "alerts.read"
	if write {
		permission = "alerts.act"
	}
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}
	collection := parts[0] == "alerts"
	cancel := !collection && len(parts) == 3 && parts[2] == "cancel"
	if len(parts) < 2 || parts[1] == "" || !collection && !cancel && len(parts) != 2 {
		return businessError(result, 404, "NOT_FOUND", "调查路径无效")
	}
	if collection && !write && r.Method != http.MethodGet {
		return methodNotAllowed(w, result, "GET, POST")
	}
	if cancel && !write {
		return methodNotAllowed(w, result, "POST")
	}
	if !collection && !cancel && r.Method != http.MethodGet {
		return methodNotAllowed(w, result, "GET")
	}
	s := deps.Agent
	if s == nil {
		return businessError(result, 503, "AGENT_UNAVAILABLE", "调查服务不可用")
	}
	ctx, id := r.Context(), parts[1]
	var err error
	status = 200
	switch {
	case collection && !write:
		limit, offset, e := pageQuery(r)
		if e != nil {
			err = agent.ErrInput
		} else {
			result.Data, err = s.History(ctx, id, limit, offset)
		}
	case r.URL.RawQuery != "":
		err = agent.ErrInput
	case cancel:
		if readJSON(w, r, &struct{}{}) != nil {
			err = agent.ErrInput
		} else {
			result.Data, err = s.Cancel(ctx, session.User.ID, result.RequestID, idempotencyKey(r), id)
		}
	case collection:
		status = 202
		var input struct {
			Goal string `json:"goal"`
		}
		if readJSON(w, r, &input) != nil {
			err = agent.ErrInput
		} else {
			result.Data, err = s.Start(ctx, session.User.ID, result.RequestID, idempotencyKey(r), id, input.Goal)
		}
	default:
		result.Data, err = s.Detail(ctx, id)
	}
	switch err {
	case nil:
		return status
	case agent.ErrInput:
		return businessError(result, 422, "INPUT_INVALID", err.Error())
	case agent.ErrDenied:
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case agent.ErrConflict:
		return businessError(result, 409, "INVESTIGATION_CONFLICT", err.Error())
	case agent.ErrBusy:
		return businessError(result, 429, "INVESTIGATION_BUSY", err.Error())
	case agent.ErrDisabled:
		return businessError(result, 503, "AGENT_DISABLED", err.Error())
	}
	if errors.Is(err, sql.ErrNoRows) {
		return businessError(result, 404, "NOT_FOUND", "告警或调查不存在")
	}
	return businessError(result, 500, "INVESTIGATION_FAILED", "调查数据访问失败")
}
