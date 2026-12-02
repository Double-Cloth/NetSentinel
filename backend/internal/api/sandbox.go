package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
)

func handleSandbox(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response, parts []string) int {
	session, status := businessSession(r, deps, result, false, r.Method != http.MethodGet)
	if status != 0 {
		return status
	}
	if session.User.Role == auth.Auditor {
		return businessError(result, 403, "PERMISSION_DENIED", "审计者不能执行或查看沙箱")
	}
	if deps.Analysis == nil {
		return businessError(result, 503, "ANALYSIS_UNAVAILABLE", "分析服务暂不可用")
	}
	if r.URL.RawQuery != "" {
		return ruleResult(deps, result, auth.ErrInput)
	}
	var err error
	if len(parts) == 3 {
		if r.Method != http.MethodGet {
			return ruleMethod(w, result, "GET")
		}
		result.Data, err = deps.Analysis.Sandbox(r.Context(), session.User.ID, parts[2])
	} else {
		if r.Method != http.MethodPost {
			return ruleMethod(w, result, "POST")
		}
		if len(r.Header.Values("Idempotency-Key")) != 1 {
			return businessError(result, 422, "IDEMPOTENCY_KEY_REQUIRED", "请提供唯一 Idempotency-Key")
		}
		var raw []byte
		raw, err = ruleBody(w, r, 65*1024)
		if err == nil {
			var input struct {
				DatasetID string          `json:"dataset_id"`
				Spec      json.RawMessage `json:"spec"`
			}
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF {
				err = auth.ErrInput
			} else {
				result.Data, err = deps.Analysis.CreateSandbox(r.Context(), session.User.ID, result.RequestID, r.Header.Get("Idempotency-Key"), input.DatasetID, input.Spec)
			}
		}
		if err == nil {
			return http.StatusAccepted
		}
	}
	switch {
	case errors.Is(err, analysis.ErrInput):
		return businessError(result, 422, "SANDBOX_INPUT_INVALID", "请选择来源匹配、包含 1 至 10000 条事件的就绪数据集，并提供有效幂等键")
	case errors.Is(err, analysis.ErrConflict):
		return businessError(result, 409, "SANDBOX_CONFLICT", "幂等键已用于不同的沙箱输入")
	case errors.Is(err, analysis.ErrQueueFull):
		w.Header().Set("Retry-After", "5")
		return businessError(result, 429, "SANDBOX_QUEUE_FULL", "沙箱队列已满，请稍后重试")
	case errors.Is(err, analysis.ErrPermission):
		return businessError(result, 403, "PERMISSION_DENIED", "当前角色无权执行或查看沙箱")
	case errors.Is(err, analysis.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", "沙箱或数据集不存在、已过期，或不属于当前用户")
	}
	return ruleResult(deps, result, err)
}
