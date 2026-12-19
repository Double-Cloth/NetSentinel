package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/engine/predicate"
)

func handleDrafts(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response, path string) int {
	const validatePath = "rules/validate"
	write := r.Method != http.MethodGet
	permission := "rules.draft"
	if path == validatePath {
		permission = "rules.validate"
	} else if r.Method == http.MethodDelete {
		permission = "rules.draft.delete"
	}
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}
	if r.URL.RawQuery != "" && (write || path != "rules/drafts") {
		return ruleResult(deps, result, auth.ErrInput)
	}
	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	ctx := r.Context()
	var err error
	switch {
	case path == "rules" && r.Method == http.MethodPost:
		var raw []byte
		raw, err = readJSONBody(w, r, 64*1024)
		if err == nil {
			var input struct {
				RuleID string `json:"rule_id"`
			}
			if json.Unmarshal(raw, &input) != nil {
				err = auth.ErrInput
			} else {
				result.Data, err = deps.Analysis.SaveDraft(ctx, input.RuleID, 0, raw, session.User.ID, result.RequestID)
			}
		}
	case path == validatePath && r.Method == http.MethodPost:
		var raw []byte
		raw, err = readJSONBody(w, r, 64*1024)
		if err == nil {
			result.Data, err = analysis.ValidateRule(raw)
		}
	case path == "rules/drafts" && r.Method == http.MethodGet:
		var q listQuery
		q, err = parseList(r, 25, "q")
		if err == nil {
			result.Data, err = deps.Analysis.Drafts(ctx, q.limit, q.offset, q.Get("q"))
		}
	case strings.HasSuffix(path, "/draft") && r.Method == http.MethodDelete:
		var input struct {
			Revision int64 `json:"draft_revision"`
		}
		if readJSON(w, r, &input) != nil || input.Revision < 1 {
			err = auth.ErrInput
		} else {
			err = deps.Analysis.DeleteRule(ctx, strings.Split(path, "/")[1], input.Revision, true, session.User.ID, result.RequestID)
			result.Data = map[string]bool{"deleted": true}
		}
	case strings.HasSuffix(path, "/draft") && r.Method == http.MethodGet:
		result.Data, err = deps.Analysis.Draft(ctx, strings.Split(path, "/")[1])
	case strings.HasSuffix(path, "/draft") && r.Method == http.MethodPut:
		var raw []byte
		raw, err = readJSONBody(w, r, 64*1024+1024)
		if err == nil {
			var input struct {
				Revision *int64          `json:"draft_revision"`
				Spec     json.RawMessage `json:"spec"`
			}
			if decodeObject(raw, &input) != nil || input.Revision == nil {
				err = auth.ErrInput
			} else {
				result.Data, err = deps.Analysis.SaveDraft(ctx, strings.Split(path, "/")[1], *input.Revision, input.Spec, session.User.ID, result.RequestID)
			}
		}
	default:
		allow := "GET, PUT, DELETE"
		if path == validatePath {
			allow = "POST"
		}
		if path == "rules/drafts" {
			allow = "GET"
		}
		return methodNotAllowed(w, result, allow)
	}
	if err == nil && path == "rules" {
		return http.StatusCreated
	}
	return ruleResult(deps, result, err)
}

func ruleResult(deps Dependencies, result *response, err error) int {
	var validation *predicate.Error
	switch {
	case err == nil:
		return http.StatusOK
	case errors.As(err, &validation):
		status := businessError(result, 422, validation.Code, validation.Message)
		result.Error.Details = []FieldError{{Path: validation.Path, Message: validation.Message}}
		return status
	case errors.Is(err, auth.ErrInput):
		return businessError(result, 422, "RULE_INPUT_INVALID", "规则请求无效或超过大小上限")
	case errors.Is(err, analysis.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", "仅启用的管理员可管理规则")
	case errors.Is(err, analysis.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", "规则、草稿或指定版本不存在")
	case errors.Is(err, analysis.ErrHostRules):
		return businessError(result, 422, "HOST_RULES_INVALID", err.Error())
	case errors.Is(err, analysis.ErrEnabledRuleLimit):
		return businessError(result, 422, "RULE_LIMIT_EXCEEDED", err.Error())
	case errors.Is(err, analysis.ErrDraftVersion), errors.Is(err, analysis.ErrRuleVersion), errors.Is(err, analysis.ErrHostChanged):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	default:
		deps.Logger.Error("规则操作失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 500, "ANALYSIS_UNAVAILABLE", "规则请求失败，请稍后重试")
	}
}
