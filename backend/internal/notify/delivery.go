// Package notify 实现飞书投递及其重试策略。
package notify

import "time"

type State string

const (
	Pending   State = "pending"
	Sending   State = "sending"
	Sent      State = "sent"
	RetryWait State = "retry_wait"
	Dead      State = "dead"
)

const maxAttempts = 5

var retryDelays = [...]time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second, 120 * time.Second}

// outcome 只包含可公开的失败码，避免把远端正文或 URL 写入历史。
type outcome struct {
	code      string
	retryable bool
}

func completeAttempt(attempt int, result outcome, now time.Time, jitter time.Duration) (State, *int64) {
	if result.code == "" {
		return Sent, nil
	}
	if !result.retryable || attempt < 1 || attempt >= maxAttempts {
		return Dead, nil
	}
	next := now.Add(retryDelays[attempt-1] + min(max(jitter, 0), time.Second)).UnixMicro()
	return RetryWait, &next
}
