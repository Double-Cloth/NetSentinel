package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleRules(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response, parts []string) int {
	path := strings.Join(parts, "/")
	if (path == "rules/sandbox" && r.Method != http.MethodGet) || (len(parts) == 3 && parts[1] == "sandbox" && !slices.Contains([]string{"draft", "publish", "enabled", "versions", "published"}, parts[2])) {
		return handleSandbox(w, r, deps, result, parts)
	}
	if (path == "rules/validate" && r.Method == http.MethodPost) || path == "rules/drafts" || (len(parts) == 3 && parts[1] != "" && parts[2] == "draft") || (len(parts) == 1 && r.Method == http.MethodPost) {
		return handleDrafts(w, r, deps, result, path)
	}
	write := r.Method != http.MethodGet
	permission := "rules.read"
	if write {
		switch {
		case path == "rules/hosts/selection":
			permission = "rules.hosts"
		case len(parts) == 3 && parts[2] == "enabled":
			permission = "rules.enable"
		case len(parts) == 3 && parts[2] == "published":
			permission = "rules.delete"
		default:
			permission = "rules.publish"
		}
	}
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}

	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	ctx := r.Context()
	var err error
	switch {
	case path == "rules/hosts/list" && !write:
		var q listQuery
		q, err = parseList(r, 25, "q")
		if err == nil {
			result.Data, err = deps.Analysis.RuleHosts(ctx, q.Get("q"), q.limit, q.offset)
		}
	case path == "rules/hosts/selection":
		q, parseErr := uniqueQuery(r.URL.RawQuery)
		if parseErr != nil || len(q) != 2 || !q.Has("source_host") || !q.Has("source") {
			return ruleResult(deps, result, auth.ErrInput)
		}
		host := analysis.RuleHost{Host: q.Get("source_host"), Source: q.Get("source")}
		switch r.Method {
		case http.MethodGet:
			result.Data, err = deps.Analysis.HostSelection(ctx, host)
		case http.MethodPut:
			var input struct {
				Version *int64    `json:"row_version"`
				Catalog string    `json:"catalog"`
				IDs     *[]string `json:"rule_ids"`
			}
			if readJSON(w, r, &input) != nil || input.Version == nil || input.IDs == nil {
				err = auth.ErrInput
			} else {
				result.Data, err = deps.Analysis.SaveHostSelection(ctx, host, *input.Version, input.Catalog, *input.IDs, session.User.ID, result.RequestID)
			}
		default:
			return methodNotAllowed(w, result, "GET, PUT")
		}
	case path == "rules" && !write:
		var filter analysis.RuleFilter
		filter, err = ruleFilter(r.URL.RawQuery)
		if err == nil {
			result.Data, err = deps.Analysis.Rules(ctx, filter)
		}
	case len(parts) == 3 && parts[1] != "" && parts[2] == "versions":
		if write {
			return methodNotAllowed(w, result, http.MethodGet)
		}
		var limit, offset int
		limit, offset, err = pageQuery(r)
		if err == nil {
			result.Data, err = deps.Analysis.Versions(ctx, parts[1], limit, offset)
		}
	case r.URL.RawQuery != "":
		err = auth.ErrInput
	case len(parts) == 3 && parts[1] != "" && parts[2] == "published" && r.Method == http.MethodDelete:
		var input struct {
			Version int64 `json:"row_version"`
		}
		if readJSON(w, r, &input) != nil || input.Version < 1 {
			err = auth.ErrInput
		} else {
			err = deps.Analysis.DeleteRule(ctx, parts[1], input.Version, false, session.User.ID, result.RequestID)
			result.Data = map[string]bool{"deleted": true}
		}
	case len(parts) == 2 && parts[1] != "" && !write:
		if session.User.Role == auth.Admin {
			result.Data, err = deps.Analysis.RuleWithDraft(ctx, parts[1])
		} else {
			result.Data, err = deps.Analysis.Published(ctx, parts[1])
		}
	case len(parts) == 4 && parts[1] != "" && parts[2] == "versions":
		if write {
			return methodNotAllowed(w, result, http.MethodGet)
		}
		v, e := strconv.Atoi(parts[3])
		if e != nil || v < 1 {
			err = auth.ErrInput
		} else {
			result.Data, err = deps.Analysis.Version(ctx, parts[1], v)
		}
	case len(parts) == 3 && parts[1] != "" && parts[2] == "publish":
		if r.Method != http.MethodPost {
			return methodNotAllowed(w, result, http.MethodPost)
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
			return methodNotAllowed(w, result, http.MethodPatch)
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

func ruleFilter(rawQuery string) (analysis.RuleFilter, error) {
	var f analysis.RuleFilter
	q, err := uniqueQuery(rawQuery)
	if err != nil {
		return f, auth.ErrInput
	}
	for name, values := range q {
		value := values[0]
		switch name {
		case "q":
			if len(value) > 256 {
				return f, auth.ErrInput
			}
			f.Search = strings.TrimSpace(value)
		case "severity":
			if !slices.Contains([]string{"low", "medium", "high", "critical"}, value) {
				return f, auth.ErrInput
			}
			f.Severity = value
		case "deleted":
			if value != "true" && value != "false" {
				return f, auth.ErrInput
			}
			f.Deleted = value == "true"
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
