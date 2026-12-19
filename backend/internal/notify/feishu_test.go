package notify

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const syntheticWebhook = "https://open.feishu.cn/open-apis/bot/v2/hook/synthetic"

func TestDeliveryOutcomes(t *testing.T) {
	now := time.Unix(1599360473, 0)
	for _, tc := range []struct {
		name string
		http int
		body string
		err  error
		want outcome
	}{
		{"成功", 200, `{"code":0}`, nil, outcome{}},
		{"签名错误", 200, `{"code":19021,"msg":"不公开的响应"}`, nil, outcome{"SIGNATURE_REJECTED", false}},
		{"业务限流", 200, `{"code":11232}`, nil, outcome{"RATE_LIMITED", true}},
		{"约束错误", 200, `{"code":19022}`, nil, outcome{"REMOTE_REJECTED", false}},
		{"响应缺少业务码", 200, `{}`, nil, outcome{"RESPONSE_INVALID", true}},
		{"重定向", 307, "", nil, outcome{"HTTP_REJECTED", false}},
		{"HTTP 限流", 429, "", nil, outcome{"RATE_LIMITED", true}},
		{"远端故障", 503, "", nil, outcome{"REMOTE_UNAVAILABLE", true}},
		{"超时", 0, "", context.DeadlineExceeded, outcome{"TIMEOUT", true}},
		{"证书校验失败", 0, "", &tls.CertificateVerificationError{Err: errors.New(syntheticWebhook)}, outcome{"TLS_CERTIFICATE_ERROR", true}},
		{"断连", 0, "", errors.New(syntheticWebhook), outcome{"NETWORK_ERROR", true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := newFeishuSender(roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				var body struct {
					Timestamp string            `json:"timestamp"`
					Sign      string            `json:"sign"`
					Content   map[string]string `json:"content"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != "POST" ||
					body.Timestamp != "1599360473" || body.Sign != "NSnW6MS/eVwud9zZ0LKWgK0tWrY11uz1jIBEMWM+m/0=" ||
					body.Content["text"] != "合成通知" {
					t.Fatalf("请求格式或签名错误: %+v %v", body, err)
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return &http.Response{
					StatusCode: tc.http, Body: io.NopCloser(strings.NewReader(tc.body)),
					Header: http.Header{"Location": []string{"https://example.invalid"}},
				}, nil
			}))
			if got := s.send(t.Context(), credentials{syntheticWebhook, "synthetic-key"}, "合成通知", now); got != tc.want || calls != 1 {
				t.Fatalf("结果 %+v，期望 %+v，请求次数 %d", got, tc.want, calls)
			}
		})
	}
}

func TestRetryBudgetAndBackoff(t *testing.T) {
	now := time.Unix(100, 0)
	timeout := outcome{"TIMEOUT", true}
	for i, delay := range []int{5, 15, 45, 120} {
		state, next := completeAttempt(i+1, timeout, now, 2*time.Second)
		if state != RetryWait || next == nil || *next != now.Add(time.Duration(delay+1)*time.Second).UnixMicro() {
			t.Fatalf("第 %d 次未按上限退避: %s %v", i+1, state, next)
		}
	}
	for _, tc := range []struct {
		attempt int
		result  outcome
		state   State
	}{{5, timeout, Dead}, {1, outcome{"SIGNATURE_REJECTED", false}, Dead}, {5, outcome{}, Sent}} {
		if state, next := completeAttempt(tc.attempt, tc.result, now, 0); state != tc.state || next != nil {
			t.Fatalf("终态错误: %s %v", state, next)
		}
	}
}

func TestWebhookRestriction(t *testing.T) {
	if !validWebhook(syntheticWebhook) {
		t.Fatal("官方地址应可用")
	}
	for _, value := range []string{
		"http://open.feishu.cn/open-apis/bot/v2/hook/synthetic",
		"https://open.feishu.cn.example.invalid/open-apis/bot/v2/hook/synthetic",
		"https://open.feishu.cn:443/open-apis/bot/v2/hook/synthetic",
		"https://user@open.feishu.cn/open-apis/bot/v2/hook/synthetic",
		syntheticWebhook + "?secret=synthetic", syntheticWebhook + "#",
		"https://open.feishu.cn/open-apis/bot/v2/hook/%2e%2e",
	} {
		if validWebhook(value) {
			t.Errorf("不应允许 %s", value)
		}
	}
}
