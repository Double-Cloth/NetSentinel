// Package agent 提供工作台对话、内置工具和有界的只读证据调查。
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Config struct {
	Enabled                bool
	BaseURL, Model, APIKey string
}

type model interface {
	next(context.Context, []message, []object) (call, error)
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
	Calls   []call `json:"tool_calls,omitempty"`
	CallID  string `json:"tool_call_id,omitempty"`
}
type call struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function function `json:"function"`
}
type function struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chat struct {
	endpoint, name, key string
	client              *http.Client
	deepseek            bool
}

func adapter(cfg Config) (model, string) {
	if !cfg.Enabled {
		return nil, "模型未启用"
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost"))) ||
		strings.TrimSpace(cfg.Model) == "" || strings.TrimSpace(cfg.APIKey) == "" {
		return nil, "模型配置缺失或地址无效，请联系管理员"
	}
	return &chat{
		endpoint: u.JoinPath("chat/completions").String(), name: cfg.Model, key: cfg.APIKey,
		deepseek: strings.EqualFold(u.Hostname(), "api.deepseek.com"),
		client: &http.Client{
			Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, ""
}

// 只把本地定义的错误提示交给工作台或调查记录，不透传上游正文、请求地址或凭据。
type modelFailure string

func (e modelFailure) Error() string        { return string(e) }
func (e modelFailure) Is(target error) bool { return target == ErrChat }

var (
	errProtocol  = modelFailure("模型响应不符合工具调用约定，请检查 Function Calling 支持")
	errModel     = modelFailure("模型服务请求失败，请检查配置和服务状态")
	errModelRate = modelFailure("模型服务请求过于频繁，请稍后重试或改用本地技能")
	errBudget    = errors.New("调查预算耗尽")
	identifier   = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
)

func (c *chat) next(ctx context.Context, messages []message, tools []object) (call, error) {
	reply, err := c.complete(ctx, messages, tools, "required")
	if err != nil {
		return call{}, err
	}
	// 调查每轮仅领取首项，运行器核验后仅回传这一对调用和观察，再让模型决定下一步。
	return reply.Calls[0], nil
}

func (c *chat) complete(ctx context.Context, messages []message, tools []object, choice string) (message, error) {
	params := object{"model": c.name, "messages": messages, "tools": tools, "tool_choice": choice, "max_tokens": 1200}
	if c.deepseek {
		// 不回传推理内容。DeepSeek 可能一次提出多个调用，数量与执行次序由服务端控制。
		params["thinking"] = object{"type": "disabled"}
	} else {
		params["parallel_tool_calls"] = false
	}
	body, err := json.Marshal(params)
	if err != nil || len(body) > 64<<10 {
		return message{}, errBudget
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return message{}, errModel
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	res, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return message{}, modelFailure("模型请求超时，请重试或改用本地技能")
		}
		return message{}, modelFailure("无法连接模型服务，请检查服务地址和网络")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return message{}, modelFailure("模型服务鉴权失败，请联系管理员检查 API 密钥和权限")
	case http.StatusPaymentRequired:
		return message{}, modelFailure("模型服务余额不足，请联系管理员检查账户余额")
	case http.StatusTooManyRequests:
		return message{}, errModelRate
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return message{}, modelFailure("模型服务拒绝请求，请检查服务地址、模型名称和工具调用支持")
	default:
		return message{}, errModel
	}
	var response struct {
		Choices []struct {
			Message      message `json:"message"`
			FinishReason string  `json:"finish_reason"`
		} `json:"choices"`
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(raw) > 65536 || jsonv2.Unmarshal(raw, &response) != nil || len(response.Choices) != 1 || response.Choices[0].Message.Role != "assistant" {
		return message{}, errProtocol
	}
	reply := response.Choices[0].Message
	if response.Choices[0].FinishReason == "length" {
		return message{}, modelFailure("模型回复过长，请缩小查询范围后重试")
	}
	calls := reply.Calls
	if choice != "required" && len(calls) == 0 && strings.TrimSpace(reply.Content) != "" && len(reply.Content) <= 8192 {
		return reply, nil
	}
	if choice == "none" && len(calls) > 0 {
		// 部分兼容端点仍会请求工具。收尾轮绝不执行它们。
		return message{}, errBudget
	}
	// 协议包大小与实际可执行的查询数分别限制。调查保留原来的单轮上限。
	maxCalls := 1
	if c.deepseek {
		maxCalls = 5
		if choice == "auto" {
			maxCalls = 20
		}
	}
	if len(calls) == 0 || len(calls) > maxCalls {
		return message{}, errProtocol
	}
	seen := make(map[string]bool, len(calls))
	for _, call := range calls {
		if call.Type != "function" || !identifier.MatchString(call.ID) || seen[call.ID] ||
			!identifier.MatchString(call.Function.Name) || len(call.Function.Arguments) > 4096 {
			return message{}, errProtocol
		}
		seen[call.ID] = true
	}
	reply.Content = ""
	return reply, nil
}
