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
	next(context.Context, []message) (call, error)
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
}

func adapter(cfg Config) (model, string) {
	if !cfg.Enabled {
		return nil, "Agent 调查未启用"
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost"))) ||
		strings.TrimSpace(cfg.Model) == "" || strings.TrimSpace(cfg.APIKey) == "" {
		return nil, "模型配置缺失或地址无效，请联系管理员"
	}
	return &chat{u.JoinPath("chat/completions").String(), cfg.Model, cfg.APIKey, &http.Client{
		Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, ""
}

var (
	errProtocol = errors.New("模型未返回单个有效工具调用，请检查 Function Calling 支持")
	errModel    = errors.New("模型服务请求失败，请检查配置和服务状态")
	errBudget   = errors.New("调查预算耗尽")
	identifier  = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
)

func (c *chat) next(ctx context.Context, messages []message) (call, error) {
	reply, err := c.complete(ctx, messages, schemas, "required")
	if err != nil {
		return call{}, err
	}
	return reply.Calls[0], nil
}

func (c *chat) complete(ctx context.Context, messages []message, tools []object, choice string) (message, error) {
	body, err := json.Marshal(object{"model": c.name, "messages": messages, "tools": tools, "tool_choice": choice, "parallel_tool_calls": false, "max_tokens": 1200})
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
		return message{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == 400 || res.StatusCode == 422 {
		return message{}, errProtocol
	}
	if res.StatusCode != 200 {
		return message{}, errModel
	}
	var response struct {
		Choices []struct {
			Message message `json:"message"`
		} `json:"choices"`
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 65537))
	if err != nil || len(raw) > 65536 || jsonv2.Unmarshal(raw, &response) != nil || len(response.Choices) != 1 || response.Choices[0].Message.Role != "assistant" {
		return message{}, errProtocol
	}
	reply := response.Choices[0].Message
	calls := reply.Calls
	if choice == "auto" && len(calls) == 0 && strings.TrimSpace(reply.Content) != "" && len(reply.Content) <= 8192 {
		return reply, nil
	}
	if len(calls) != 1 || calls[0].Type != "function" || !identifier.MatchString(calls[0].ID) || !identifier.MatchString(calls[0].Function.Name) || len(calls[0].Function.Arguments) > 4096 {
		return message{}, errProtocol
	}
	reply.Content = ""
	return reply, nil
}
