package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const sendTimeout = 5 * time.Second

var hookPath = regexp.MustCompile(`^/open-apis/bot/v2/hook/[A-Za-z0-9_-]{1,128}$`)

func validWebhook(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Host == "open.feishu.cn" &&
		u.User == nil && hookPath.MatchString(u.EscapedPath()) && u.RawQuery == "" &&
		!u.ForceQuery && !strings.Contains(value, "#")
}

type credentials struct {
	Webhook string `json:"webhook"`
	Secret  string `json:"secret"`
}

type feishuSender struct{ client *http.Client }

func newFeishuSender(transport http.RoundTripper) feishuSender {
	return feishuSender{client: &http.Client{
		Timeout:   sendTimeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func signature(timestamp, secret string) string {
	mac := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (s feishuSender) send(ctx context.Context, config credentials, text string, now time.Time) outcome {
	if !validWebhook(config.Webhook) {
		return outcome{code: "WEBHOOK_INVALID"}
	}
	message := struct {
		Type      string            `json:"msg_type"`
		Content   map[string]string `json:"content"`
		Timestamp string            `json:"timestamp,omitempty"`
		Sign      string            `json:"sign,omitempty"`
	}{Type: "text", Content: map[string]string{"text": text}}
	if config.Secret != "" {
		message.Timestamp = strconv.FormatInt(now.Unix(), 10)
		message.Sign = signature(message.Timestamp, config.Secret)
	}
	body, err := json.Marshal(message)
	if err != nil || len(body) > 20*1024 {
		return outcome{code: "MESSAGE_INVALID"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, config.Webhook, bytes.NewReader(body))
	if err != nil {
		return outcome{code: "WEBHOOK_INVALID"}
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client.Do(request)
	if err != nil {
		return transportFailure(err)
	}
	defer response.Body.Close()
	switch {
	case response.StatusCode == http.StatusTooManyRequests:
		return outcome{code: "RATE_LIMITED", retryable: true}
	case response.StatusCode >= 500:
		return outcome{code: "REMOTE_UNAVAILABLE", retryable: true}
	case response.StatusCode < 200 || response.StatusCode >= 300:
		return outcome{code: "HTTP_REJECTED"}
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 16*1024+1))
	if err != nil {
		return transportFailure(err)
	}
	var reply struct {
		Code *int `json:"code"`
	}
	if len(raw) > 16*1024 || json.Unmarshal(raw, &reply) != nil || reply.Code == nil {
		return outcome{code: "RESPONSE_INVALID", retryable: true}
	}
	switch *reply.Code {
	case 0:
		return outcome{}
	case 11232:
		return outcome{code: "RATE_LIMITED", retryable: true}
	case 19021:
		return outcome{code: "SIGNATURE_REJECTED"}
	default:
		return outcome{code: "REMOTE_REJECTED"}
	}
}

func transportFailure(err error) outcome {
	var certificate *tls.CertificateVerificationError
	if errors.As(err, &certificate) {
		return outcome{code: "TLS_CERTIFICATE_ERROR", retryable: true}
	}
	var network net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) {
		return outcome{code: "TIMEOUT", retryable: true}
	}
	return outcome{code: "NETWORK_ERROR", retryable: true}
}
