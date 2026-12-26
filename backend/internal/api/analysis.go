package api

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleAnalysis(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	parts := strings.Split(path, "/")
	if parts[0] == "alerts" && len(parts) == 3 && parts[2] == "investigations" {
		return handleInvestigations(w, r, deps, result, parts)
	}
	if parts[0] == "rules" {
		return handleRules(w, r, deps, result, parts)
	}
	if parts[0] == "alerts" && ((len(parts) == 3 && slices.Contains([]string{"claim", "assign", "actions"}, parts[2])) || path == "alerts/assignees") {
		return handleAlertActions(w, r, deps, result, parts)
	}
	write := r.Method != http.MethodGet && path != "metrics/summary"
	permission := "tasks.read"
	switch {
	case path == "metrics/summary":
		permission = "metrics.read"
	case parts[0] == "tasks" && r.Method == http.MethodDelete:
		permission = "tasks.delete"
	case parts[0] == "tasks" && r.Method == http.MethodPatch:
		permission = "tasks.edit"
	case write && len(parts) == 3 && parts[2] == "rerun":
		permission = "tasks.rerun"
	case write:
		permission = "tasks.create"
	case parts[0] == "alerts" || len(parts) == 3 && parts[2] == "alerts":
		permission = "alerts.read"
	}
	session, status := businessSession(r, deps, result, permission, write)
	if status != 0 {
		return status
	}
	if path == "metrics/summary" && r.Method != http.MethodGet {
		return methodNotAllowed(w, result, "GET")
	}
	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	if len(parts) > 1 && parts[1] == "" {
		return businessError(result, 404, "NOT_FOUND", "请求的资源不存在")
	}
	var err error
	status = http.StatusOK
	if parts[0] == "tasks" && len(parts) == 2 && parts[1] != "" && (r.Method == http.MethodDelete || r.Method == http.MethodPatch) {
		remove := r.Method == http.MethodDelete
		var name string
		var input struct {
			Version int64 `json:"row_version"`
		}
		if remove {
			err = readJSON(w, r, &input)
		} else {
			name, input.Version, err = readDisplayName(w, r)
		}
		if err != nil || input.Version < 1 || r.URL.RawQuery != "" {
			err = analysis.ErrInput
		} else {
			err = deps.Analysis.ManageTask(r.Context(), parts[1], input.Version, name, remove, session.User.ID, result.RequestID)
			result.Data = map[string]any{"deleted": remove, "row_version": input.Version + 1}
		}
	} else if write {
		if r.Method != http.MethodPost || parts[0] != "tasks" {
			return businessError(result, 501, "NOT_IMPLEMENTED", "此操作尚未实现。可创建分析任务或重跑已结束的任务")
		}
		if r.URL.RawQuery != "" {
			return businessError(result, 422, "ANALYSIS_INPUT_INVALID", analysis.ErrInput.Error())
		}
		key := idempotencyKey(r)
		if key == "" {
			return businessError(result, 422, "IDEMPOTENCY_KEY_REQUIRED", "请提供唯一 Idempotency-Key")
		}
		switch {
		case len(parts) == 1:
			var input struct {
				DatasetID string              `json:"dataset_id"`
				Rules     *[]analysis.RuleRef `json:"rules"`
			}
			// 省略时保留 nil 切片以选用主机规则，显式 null 会清空指针，应拒绝。
			input.Rules = new([]analysis.RuleRef)
			err = readJSONLimit(w, r, &input, 16*1024)
			if err == nil && input.Rules == nil {
				err = analysis.ErrInput
			}
			if err == nil {
				result.Data, err = deps.Analysis.Create(r.Context(), session.User.ID, result.RequestID, key, input.DatasetID, "", (*input.Rules)...)
			}
		case len(parts) == 3 && parts[2] == "rerun":
			err = readJSON(w, r, &struct{}{})
			if err == nil {
				result.Data, err = deps.Analysis.Create(r.Context(), session.User.ID, result.RequestID, key, "", parts[1])
			}
		default:
			err = analysis.ErrNotFound
		}
		status = http.StatusAccepted
	} else {
		var f analysisFilterParams
		f, err = analysisFilter(r)
		if err == nil {
			switch {
			case path == "metrics/summary":
				result.Data, err = deps.Analysis.Summary(r.Context(), f.FromUS, f.ToUS)
			case path == "tasks":
				result.Data, err = deps.Analysis.Tasks(r.Context(), f.Filter)
			case len(parts) == 2 && parts[0] == "tasks":
				result.Data, err = deps.Analysis.Task(r.Context(), parts[1])
			case path == "alerts" || (len(parts) == 3 && parts[0] == "tasks" && parts[2] == "alerts"):
				if parts[0] == "tasks" {
					f.TaskID = parts[1]
				}
				if f.summary {
					result.Data, err = deps.Analysis.AlertSummaries(r.Context(), f.Filter)
				} else {
					result.Data, err = deps.Analysis.Alerts(r.Context(), f.Filter)
				}
			case len(parts) == 2 && parts[0] == "alerts":
				result.Data, err = deps.Analysis.Alert(r.Context(), parts[1])
			case len(parts) == 3 && parts[0] == "alerts" && parts[2] == "evidence":
				result.Data, err = deps.Analysis.Evidence(r.Context(), parts[1], f.Filter)
			default:
				err = analysis.ErrNotFound
			}
		}
	}
	if err == nil {
		return status
	}
	switch {
	case errors.Is(err, analysis.ErrNoMatchingRules):
		return businessError(result, 422, "NO_MATCHING_RULES", err.Error())
	case errors.Is(err, analysis.ErrRuleLimit):
		return businessError(result, 422, "RULE_LIMIT_EXCEEDED", err.Error())
	case errors.Is(err, analysis.ErrEngineVersion):
		return businessError(result, 409, "ENGINE_VERSION_UNAVAILABLE", err.Error())
	case errors.Is(err, analysis.ErrSnapshot):
		return businessError(result, 409, "INPUT_SNAPSHOT_INVALID", err.Error())
	case errors.Is(err, analysis.ErrInput), errors.Is(err, auth.ErrInput):
		if path == "metrics/summary" {
			return businessError(result, 422, "METRICS_INPUT_INVALID", "请核对统计范围和时间顺序")
		}
		return businessError(result, 422, "ANALYSIS_INPUT_INVALID", analysis.ErrInput.Error())
	case errors.Is(err, analysis.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, analysis.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", err.Error())
	case errors.Is(err, analysis.ErrTaskVersion):
		return businessError(result, 409, "VERSION_CONFLICT", err.Error())
	case errors.Is(err, analysis.ErrConflict):
		return businessError(result, 409, "ANALYSIS_CONFLICT", err.Error())
	case errors.Is(err, analysis.ErrQueueFull):
		w.Header().Set("Retry-After", "5")
		return businessError(result, 429, "ANALYSIS_QUEUE_FULL", err.Error())
	default:
		deps.Logger.Error("分析或告警请求失败", "request_id", result.RequestID, "error", err)
		return businessError(result, 500, "ANALYSIS_UNAVAILABLE", "请求失败，请稍后重试")
	}
}

type analysisFilterParams struct {
	analysis.Filter
	summary bool
}

func analysisFilter(r *http.Request) (analysisFilterParams, error) {
	path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
	parts := strings.Split(path, "/")
	allowed := []string{}
	switch {
	case path == "metrics/summary":
		allowed = []string{"from_us", "to_us"}
	case path == "tasks":
		allowed = []string{"status", "dataset_id", "source_host", "q", "origin", "from_us", "to_us"}
	case path == "alerts":
		allowed = []string{"view", "source_host", "status", "dataset_id", "severity", "rule_id", "src_ip", "task_id", "assignee_id", "from_us", "to_us"}
	case len(parts) == 3 && parts[0] == "tasks" && parts[2] == "alerts":
		allowed = []string{"view", "status", "dataset_id", "severity", "rule_id", "src_ip", "from_us", "to_us"}
	case len(parts) == 2:
		if r.URL.RawQuery != "" {
			return analysisFilterParams{}, analysis.ErrInput
		}
	}
	q, err := parseList(r, 25, allowed...)
	if err != nil || (path == "metrics/summary" && (q.Has("offset") || q.Has("limit"))) {
		return analysisFilterParams{}, analysis.ErrInput
	}
	f := analysis.Filter{Limit: q.limit, Offset: q.offset, FromUS: q.from, ToUS: q.to, Status: q.Get("status"), DatasetID: q.Get("dataset_id"), Severity: q.Get("severity"), RuleID: q.Get("rule_id"), IP: q.Get("src_ip"), TaskID: q.Get("task_id")}
	f.AssigneeID = q.Get("assignee_id")
	statuses := []string{"open", "acknowledged", "closed", "false_positive", "active"}
	f.SourceHost = q.Get("source_host")
	if path == "tasks" {
		f.Origin = q.Get("origin")
		f.Search = q.Get("q")
		if !slices.Contains([]string{"", "manual", "automatic", "rerun"}, f.Origin) {
			return analysisFilterParams{}, analysis.ErrInput
		}
		statuses = []string{"queued", "running", "committing", "succeeded", "failed"}
	}
	if (f.Status != "" && !slices.Contains(statuses, f.Status)) || (f.Severity != "" && !slices.Contains([]string{"low", "medium", "high", "critical"}, f.Severity)) {
		err = analysis.ErrInput
	}
	if q.Has("view") && q.Get("view") != "summary" {
		return analysisFilterParams{}, analysis.ErrInput
	}
	return analysisFilterParams{Filter: f, summary: q.Has("view")}, err
}
