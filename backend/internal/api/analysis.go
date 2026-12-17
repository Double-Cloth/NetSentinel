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
	if parts[0] == "rules" {
		return handleRules(w, r, deps, result, parts)
	}
	if parts[0] == "alerts" && ((len(parts) == 3 && slices.Contains([]string{"claim", "assign", "actions"}, parts[2])) || path == "alerts/assignees") {
		return handleAlertActions(w, r, deps, result, parts)
	}
	write := r.Method != http.MethodGet && path != "metrics/summary"
	session, status := businessSession(r, deps, result, false, write)
	if status != 0 {
		return status
	}
	if path == "metrics/summary" && r.Method != http.MethodGet {
		return ruleMethod(w, result, "GET")
	}
	if write && session.User.Role == auth.Auditor {
		return businessError(result, 403, "PERMISSION_DENIED", "审计者仅可查看分析与告警")
	}
	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	var err error
	status = http.StatusOK
	if write {
		if r.Method != http.MethodPost || parts[0] != "tasks" {
			return businessError(result, 501, "NOT_IMPLEMENTED", "此操作尚未实现。可创建分析任务或重跑已结束的任务")
		}
		if len(r.Header.Values("Idempotency-Key")) != 1 {
			return businessError(result, 422, "IDEMPOTENCY_KEY_REQUIRED", "请提供唯一 Idempotency-Key")
		}
		switch {
		case len(parts) == 1:
			var input struct {
				DatasetID string             `json:"dataset_id"`
				Rules     []analysis.RuleRef `json:"rules,omitempty"`
			}
			err = readJSON(w, r, &input)
			if err == nil {
				result.Data, err = deps.Analysis.Create(r.Context(), session.User.ID, result.RequestID, r.Header.Get("Idempotency-Key"), input.DatasetID, "", input.Rules...)
			}
		case len(parts) == 3 && parts[2] == "rerun":
			err = readJSON(w, r, &struct{}{})
			if err == nil {
				result.Data, err = deps.Analysis.Create(r.Context(), session.User.ID, result.RequestID, r.Header.Get("Idempotency-Key"), "", parts[1])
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
	case errors.Is(err, analysis.ErrInput), errors.Is(err, auth.ErrInput):
		if path == "metrics/summary" {
			return businessError(result, 422, "METRICS_INPUT_INVALID", "请核对统计范围和时间顺序")
		}
		return businessError(result, 422, "ANALYSIS_INPUT_INVALID", analysis.ErrInput.Error())
	case errors.Is(err, analysis.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	case errors.Is(err, analysis.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", err.Error())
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
		allowed = []string{"status", "dataset_id", "source_host"}
	case path == "alerts":
		allowed = []string{"view", "status", "dataset_id", "severity", "rule_id", "src_ip", "task_id", "assignee_id", "from_us", "to_us"}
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
	if path == "tasks" {
		f.SourceHost = q.Get("source_host")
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
