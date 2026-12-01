package api

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleRules(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response, parts []string) int {
	path := strings.Join(parts, "/")
	if (path == "rules/validate" && r.Method == http.MethodPost) || path == "rules/drafts" || (len(parts) == 3 && parts[1] != "" && parts[2] == "draft") || (len(parts) == 1 && r.Method == http.MethodPost) {
		return handleDrafts(w, r, deps, result, path)
	}
	write := r.Method != http.MethodGet
	sandbox := path == "rules/sandbox" && r.Method == http.MethodPost
	session, status := businessSession(r, deps, result, write && !sandbox, write)
	if status != 0 {
		return status
	}
	if sandbox && session.User.Role == auth.Auditor {
		return businessError(result, 403, "PERMISSION_DENIED", "当前角色只能查看已发布规则")
	}
	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	ctx := r.Context()
	var err error
	switch {
	case path == "rules" && !write:
		var filter analysis.RuleFilter
		filter, err = ruleFilter(r.URL.RawQuery)
		if err == nil {
			result.Data, err = deps.Analysis.Rules(ctx, filter)
		}
	case len(parts) == 3 && parts[1] != "" && parts[2] == "versions":
		if write {
			return ruleMethod(w, result, http.MethodGet)
		}
		var limit, offset int
		limit, offset, err = pageQuery(r)
		if err == nil {
			result.Data, err = deps.Analysis.Versions(ctx, parts[1], limit, offset)
		}
	case r.URL.RawQuery != "":
		err = auth.ErrInput
	case sandbox:
		return businessError(result, 501, "NOT_IMPLEMENTED", "规则沙箱尚在开发中")
	case len(parts) == 2 && parts[1] != "" && !write:
		if session.User.Role == auth.Admin {
			result.Data, err = deps.Analysis.RuleWithDraft(ctx, parts[1])
		} else {
			result.Data, err = deps.Analysis.Published(ctx, parts[1])
		}
	case len(parts) == 4 && parts[1] != "" && parts[2] == "versions":
		if write {
			return ruleMethod(w, result, http.MethodGet)
		}
		v, e := strconv.Atoi(parts[3])
		if e != nil || v < 1 {
			err = auth.ErrInput
		} else {
			result.Data, err = deps.Analysis.Version(ctx, parts[1], v)
		}
	case len(parts) == 3 && parts[1] != "" && parts[2] == "publish":
		if r.Method != http.MethodPost {
			return ruleMethod(w, result, http.MethodPost)
		}
		var input struct {
			Revision   *int64 `json:"draft_revision"`
			RowVersion *int64 `json:"row_version"`
		}
		err = readJSON(w, r, &input)
		if err == nil && (input.Revision == nil || *input.Revision < 1 || input.RowVersion == nil || *input.RowVersion < 0) {
			err = auth.ErrInput
		}
		if err == nil {
			result.Data, err = deps.Analysis.Publish(ctx, parts[1], *input.Revision, *input.RowVersion, session.User.ID, result.RequestID)
		}
		if err == nil {
			return http.StatusCreated
		}
	case len(parts) == 3 && parts[1] != "" && parts[2] == "enabled":
		if r.Method != http.MethodPatch {
			return ruleMethod(w, result, http.MethodPatch)
		}
		var input struct {
			Enabled    *bool  `json:"enabled"`
			RowVersion *int64 `json:"row_version"`
		}
		err = readJSON(w, r, &input)
		if err == nil && (input.Enabled == nil || input.RowVersion == nil || *input.RowVersion < 1) {
			err = auth.ErrInput
		}
		if err == nil {
			result.Data, err = deps.Analysis.SetRuleEnabled(ctx, parts[1], *input.Enabled, *input.RowVersion, session.User.ID, result.RequestID)
		}
	default:
		err = analysis.ErrNotFound
	}
	return ruleResult(deps, result, err)
}

func ruleMethod(w http.ResponseWriter, result *response, allow string) int {
	w.Header().Set("Allow", allow)
	return businessError(result, 405, "METHOD_NOT_ALLOWED", "请求方法不受支持")
}

func ruleFilter(rawQuery string) (analysis.RuleFilter, error) {
	var f analysis.RuleFilter
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return f, auth.ErrInput
	}
	for name, values := range q {
		if len(values) != 1 {
			return f, auth.ErrInput
		}
		value := values[0]
		switch name {
		case "source":
			if value != "ssh" && value != "nginx" {
				return f, auth.ErrInput
			}
			f.Source = value
		case "type":
			if !slices.Contains([]string{"count", "distinct", "sequence"}, value) {
				return f, auth.ErrInput
			}
			f.Type = value
		case "enabled":
			if value != "true" && value != "false" {
				return f, auth.ErrInput
			}
			enabled := value == "true"
			f.Enabled = &enabled
		default:
			return f, auth.ErrInput
		}
	}
	return f, nil
}
