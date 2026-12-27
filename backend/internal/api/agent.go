package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/agent"
	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
)

func handleAgent(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	chat := r.URL.Path == "/api/v1/agent/chat"
	session, status := businessSession(r, deps, result, "metrics.read", chat)
	if status != 0 {
		return status
	}
	if deps.Agent == nil {
		return businessError(result, 503, "AGENT_UNAVAILABLE", "工作台助手暂不可用")
	}
	if r.URL.RawQuery != "" {
		return businessError(result, 422, "INPUT_INVALID", "此接口不接受筛选条件")
	}
	workspace := deps.Agent.Workspace(session, deps.Collection)
	if !chat {
		if r.Method != http.MethodGet {
			return methodNotAllowed(w, result, "GET")
		}
		result.Data = workspace.Capabilities()
		return 200
	}
	if r.Method != http.MethodPost {
		return methodNotAllowed(w, result, "POST")
	}
	var input agent.ChatInput
	if readJSONLimit(w, r, &input, 48<<10) != nil {
		return businessError(result, 422, "INPUT_INVALID", agent.ErrMessage.Error())
	}
	// 仅对话请求延长写入期限，覆盖模型多轮调用的总预算，仍短于同源代理超时。
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(29 * time.Second))
	authorized := func() bool {
		current, code := businessSession(r, deps, result, "metrics.read", true)
		status = code
		return code == 0 && current.User == session.User
	}
	reply, err := workspace.Chat(r.Context(), input, authorized)
	if status != 0 || !authorized() {
		if status != 0 {
			return status
		}
		return businessError(result, 403, "PERMISSION_DENIED", "账号权限已变化，请重新登录")
	}
	switch {
	case err == nil:
		result.Data = reply
		return 200
	case errors.Is(err, agent.ErrCapacity):
		return businessError(result, 429, "AGENT_BUSY", err.Error())
	case errors.Is(err, agent.ErrDenied), errors.Is(err, agent.ErrTool):
		return businessError(result, 403, "PERMISSION_DENIED", agent.ErrDenied.Error())
	case errors.Is(err, agent.ErrChat):
		return businessError(result, 502, "AGENT_MODEL_FAILED", err.Error())
	case errors.Is(err, agent.ErrDisabled):
		return businessError(result, 503, "AGENT_DISABLED", "自由对话需要配置模型。请使用内置技能或输入技能名称。")
	case errors.Is(err, agent.ErrQuery):
		return businessError(result, 503, "AGENT_QUERY_FAILED", err.Error())
	case errors.Is(err, analysis.ErrNotFound):
		return businessError(result, 404, "NOT_FOUND", err.Error())
	default:
		return businessError(result, 422, "INPUT_INVALID", err.Error())
	}
}
