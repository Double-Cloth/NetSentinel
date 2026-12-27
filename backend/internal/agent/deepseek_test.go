package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

// 按真实域名选择适配器，仅将测试请求发到回环服务。
func deepSeekClient(t *testing.T, handler http.HandlerFunc) *chat {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	m, _ := adapter(Config{true, "https://api.deepseek.com/v1", "deepseek-flash", "synthetic"})
	client := m.(*chat)
	if !client.deepseek || client.endpoint != "https://api.deepseek.com/v1/chat/completions" {
		t.Fatal("未匹配 DeepSeek 端点")
	}
	client.endpoint = server.URL
	return client
}

func TestWorkspaceDeepSeek(t *testing.T) {
	s, _, id := fixture(t, "A")
	s.model = deepSeekClient(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var input struct {
			Messages []message
			Thinking struct{ Type string }
			Choice   string `json:"tool_choice"`
		}
		if json.Unmarshal(raw, &input) != nil || input.Choice != "auto" || input.Thinking.Type != "disabled" ||
			strings.Contains(string(raw), "parallel_tool_calls") || strings.Contains(string(raw), id) ||
			strings.Contains(string(raw), "不可回传") {
			t.Error("请求协议或数据范围有误")
			return
		}
		switch len(input.Messages) {
		case 2:
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"不可回传","reasoning_content":"不可回传","tool_calls":[
				{"id":"a","type":"function","function":{"name":"workspace_summary","arguments":"{}"}},
				{"id":"b","type":"function","function":{"name":"list_alerts","arguments":"{}"}},
				{"id":"c","type":"function","function":{"name":"list_alerts","arguments":"{\"limit\":5,\"status\":\"active\",\"offset\":0}"}}
			]}}]}`)
		case 6:
			if len(input.Messages[2].Calls) != 3 || input.Messages[3].CallID != "a" ||
				input.Messages[4].CallID != "b" || input.Messages[5].CallID != "c" ||
				!strings.Contains(input.Messages[4].Content, "A1") || input.Messages[4].Content != input.Messages[5].Content {
				t.Error("同一轮调用未分别配对或对象引用不稳定")
			}
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"请查看查询结果。"}}]}`)
		default:
			t.Error("意外的对话轮次")
		}
	})
	ws := analystWorkspace(s)
	if ws.Capabilities().(object)["provider"] != "DeepSeek" {
		t.Fatal("助手未标明服务商")
	}
	out, err := ws.Chat(t.Context(), ChatInput{Message: "查看告警与值班概览"}, func() bool { return true })
	must(t, err)
	if len(out.Items) != 2 || !slices.Equal(out.Steps, []string{"workspace_summary", "list_alerts"}) || out.Answer != "请查看查询结果。" {
		t.Fatal(out)
	}
	checks := 0
	_, err = ws.Chat(t.Context(), ChatInput{Message: "再次查询"}, func() bool { checks++; return checks < 3 })
	if err != ErrDenied || checks != 3 {
		t.Fatal("未在同批查询之间复核权限")
	}
}

func TestWorkspaceChatQueryLimits(t *testing.T) {
	s, _, _ := fixture(t, "A")
	for _, mode := range []string{"多组查询", "整组超限", "重复且忽略收尾", "持续查询"} {
		t.Run(mode, func(t *testing.T) {
			var rounds atomic.Int32
			s.model = deepSeekClient(t, func(w http.ResponseWriter, r *http.Request) {
				var body struct {
					Choice   string `json:"tool_choice"`
					Messages []message
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					return
				}
				n := int(rounds.Add(1))
				next := message{Role: "assistant"}
				switch {
				case body.Choice == "none" && mode != "重复且忽略收尾":
					if mode == "整组超限" && (len(body.Messages) != 13 || !strings.Contains(body.Messages[12].Content, "上限")) {
						t.Error("被跳过的工具也必须配对回复")
					}
					next.Content = "仅汇总已核对的结果。"
				case mode == "多组查询" && n == 3:
					next.Content = "两组查询已汇总。"
				default:
					count := 1
					if mode == "整组超限" {
						count = 10
					}
					if mode == "多组查询" {
						count = 3
					}
					for i := 0; i < count; i++ {
						offset := (n-1)*count + i
						if mode == "重复且忽略收尾" {
							offset = 0
						}
						next.Calls = append(next.Calls, call{fmt.Sprintf("r%d_%d", n, i), "function", function{"list_alerts", encoded(object{"offset": offset})}})
					}
				}
				json.NewEncoder(w).Encode(object{"choices": []object{{"message": next}}})
			})
			out, err := analystWorkspace(s).Chat(t.Context(), ChatInput{Message: "汇总告警"}, func() bool { return true })
			must(t, err)
			want := map[string]struct {
				rounds int32
				steps  int
				text   string
			}{
				"多组查询":    {3, 6, "两组查询已汇总"},
				"整组超限":    {2, 8, "仅展示已核对"},
				"重复且忽略收尾": {3, 1, "部分结果"},
				"持续查询":    {5, 4, "仅汇总已核对"},
			}[mode]
			if rounds.Load() != want.rounds || len(out.Steps) != want.steps || !strings.Contains(out.Answer, want.text) || len(out.Items) != 2 || out.Proposal != nil || out.Batch != nil {
				t.Fatal(rounds.Load(), out)
			}
		})
	}
}

func TestWorkspaceRateLimitAfterQuery(t *testing.T) {
	s, _, _ := fixture(t, "A")
	var requests atomic.Int32
	s.model = deepSeekClient(t, func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"a","type":"function","function":{"name":"list_alerts","arguments":"{}"}}]}}]}`)
			return
		}
		http.Error(w, "上游敏感信息", http.StatusTooManyRequests)
	})
	out, err := analystWorkspace(s).Chat(t.Context(), ChatInput{Message: "列出告警"}, func() bool { return true })
	must(t, err)
	if requests.Load() != 2 || !strings.Contains(out.Answer, "频繁") || strings.Contains(out.Answer, "敏感信息") ||
		len(out.Items) != 2 || out.Batch != nil || out.Proposal != nil {
		t.Fatal("服务限流时不应自动重试、丢失已查结果或暴露上游内容", out)
	}
}

func TestDeepSeekBoundaries(t *testing.T) {
	s, _, _ := fixture(t, "A")
	first := call{"a", "function", function{"workspace_summary", "{}"}}
	second := call{"b", "function", function{"list_tasks", "{}"}}
	for _, calls := range [][]call{
		{first, first}, {first, {"b", "function", function{"prepare_alert", `{"id":"A1","action":"claim"}`}}},
		{first, {"b", "function", function{"list_tasks", strings.Repeat(" ", 4097)}}},
		{first, second}, // 第二轮复用原调用编号。
	} {
		s.model = deepSeekClient(t, func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(object{"choices": []object{{"message": message{Role: "assistant", Calls: calls}}}})
		})
		out, err := analystWorkspace(s).Chat(t.Context(), ChatInput{Message: "核对"}, func() bool { return true })
		if !errors.Is(err, ErrChat) || out.Proposal != nil {
			t.Fatal("错误接受越界调用", err)
		}
	}
	client := deepSeekClient(t, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(object{"choices": []object{{"message": message{Role: "assistant", Calls: []call{first, second}}}}})
	})
	got, err := client.next(t.Context(), nil, investigationSchemas("explain"))
	if err != nil || got != first {
		t.Fatal("只读调查每轮应只领取首项", err)
	}
	generic, _ := adapter(Config{true, "https://api.deepseek.com.example", "deepseek-flash", "synthetic"})
	other := generic.(*chat)
	other.endpoint = client.endpoint
	if _, err = other.next(t.Context(), nil, investigationSchemas("explain")); !errors.Is(err, errProtocol) {
		t.Fatal("其他端点仍须遵守单调用协议")
	}
}

func TestWorkspaceModelFailures(t *testing.T) {
	s, _, _ := fixture(t, "A")
	for status, want := range map[int]string{400: "模型名称", 401: "鉴权", 402: "余额", 403: "鉴权", 429: "频繁", 500: "服务状态"} {
		s.model = deepSeekClient(t, func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "上游敏感信息", status)
		})
		_, err := analystWorkspace(s).Chat(t.Context(), ChatInput{Message: "核对"}, func() bool { return true })
		if !errors.Is(err, ErrChat) || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "敏感信息") {
			t.Fatal(status, err)
		}
	}
}
