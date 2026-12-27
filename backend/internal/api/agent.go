package api

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strings"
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
	var input struct {
		agent.ChatInput
		Conversation *agent.ConversationRef `json:"conversation"`
	}
	if readJSONLimit(w, r, &input, 48<<10) != nil {
		return businessError(result, 422, "INPUT_INVALID", agent.ErrMessage.Error())
	}
	// 仅对话请求延长写入期限，覆盖模型多轮调用的总预算，仍短于同源代理超时。
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(29 * time.Second))
	authorized := func() bool {
		current, code := businessSession(r, deps, result, "metrics.read", true)
		status = code
		return code == 0 && current.User == session.User && slices.Equal(current.Permissions, session.Permissions)
	}
	var reply any
	var err error
	if input.Conversation == nil {
		reply, err = workspace.Chat(r.Context(), input.ChatInput, authorized)
	} else {
		reply, err = workspace.SavedChat(r.Context(), input.ChatInput, *input.Conversation, result.RequestID, authorized)
	}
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
	case errors.Is(err, agent.ErrConversation):
		return businessError(result, 409, "CONVERSATION_CHANGED", err.Error())
	case errors.Is(err, agent.ErrArchive):
		return businessError(result, 503, "CONVERSATION_SAVE_FAILED", err.Error())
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

const conversationsPath = "/api/v1/agent/conversations"

func handleConversations(w http.ResponseWriter, r *http.Request, deps Dependencies, result *response) int {
	session, status := businessSession(r, deps, result, "metrics.read", r.Method == http.MethodDelete)
	if status != 0 {
		return status
	}
	if deps.Agent == nil {
		return businessError(result, 503, "AGENT_UNAVAILABLE", "工作台助手暂不可用")
	}
	workspace := deps.Agent.Workspace(session, deps.Collection)
	ctx := r.Context()
	id := strings.TrimPrefix(r.URL.Path, conversationsPath+"/")
	var err error
	switch {
	case r.URL.Path == conversationsPath:
		if r.Method != http.MethodGet {
			return methodNotAllowed(w, result, "GET")
		}
		limit, offset, invalid := pageQuery(r)
		if invalid != nil {
			return businessError(result, 422, "INPUT_INVALID", "请核对对话分页参数")
		}
		result.Data, err = workspace.Conversations(ctx, limit, offset)
	case id == "" || strings.Contains(id, "/"):
		err = sql.ErrNoRows
	case r.URL.RawQuery != "":
		return businessError(result, 422, "INPUT_INVALID", "此接口不接受筛选条件")
	case r.Method == http.MethodGet:
		result.Data, err = workspace.Conversation(ctx, id)
	case r.Method == http.MethodDelete:
		var input struct {
			Version int64 `json:"row_version"`
		}
		if readJSON(w, r, &input) != nil || input.Version < 1 {
			return businessError(result, 422, "INPUT_INVALID", "请核对对话版本")
		}
		err = workspace.DeleteConversation(ctx, agent.ConversationRef{ID: id, Version: input.Version}, result.RequestID)
		result.Data = map[string]bool{"deleted": true}
	default:
		return methodNotAllowed(w, result, "GET, DELETE")
	}
	switch {
	case err == nil:
		return 200
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, agent.ErrMessage):
		return businessError(result, 404, "NOT_FOUND", "对话不存在或已删除")
	case errors.Is(err, agent.ErrConversation):
		return businessError(result, 409, "CONVERSATION_CHANGED", err.Error())
	case errors.Is(err, agent.ErrDenied):
		return businessError(result, 403, "PERMISSION_DENIED", err.Error())
	default:
		return businessError(result, 503, "CONVERSATION_UNAVAILABLE", "对话记录暂不可用，请稍后重试")
	}
}
