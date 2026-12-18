//go:build integration

package collection

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/notify"
)

// 不连接任何外部机器人，等待生产客户端自己的超时期限。
type timeoutTransport struct{}

func (timeoutTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	<-req.Context().Done()
	return nil, req.Context().Err()
}

func TestScheduledAlertThroughTimeoutBudget(t *testing.T) {
	previous := http.DefaultTransport
	http.DefaultTransport = timeoutTransport{}
	defer func() { http.DefaultTransport = previous }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	dir := t.TempDir()
	logFile := filepath.Join(dir, "ssh.log")
	service, analyses, config := setupSFTPCollection(t, dir, logFile, filepath.Join(dir, "generation"))
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, []byte("2026-11-26T10:05:00+08:00 server-node-01 sshd[21006]: Accepted password for root from 192.0.2.10 port 49106 ssh2\n")...)
	rule, err := os.ReadFile("../../../engine/testdata/rules/R-003.json")
	if err != nil {
		t.Fatal(err)
	}
	draft, err := analyses.SaveDraft(ctx, "R-003", 0, rule, "admin", "qa-draft")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = analyses.Publish(ctx, "R-003", draft.Revision, draft.RowVersion, "admin", "qa-publish"); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	rand.Read(key)
	notices, err := notify.NewService(service.db, base64.StdEncoding.EncodeToString(key), "")
	if err != nil {
		t.Fatal(err)
	}
	revision, on := int64(0), true
	_, err = notices.UpdateConfig(ctx, "admin", "qa-config", notify.ConfigUpdate{Revision: &revision, Enabled: &on, Webhook: "https://open.feishu.cn/open-apis/bot/v2/hook/synthetic"})
	if err != nil {
		t.Fatal(err)
	}
	src, err := service.Create(ctx, config.Ref, Input{Name: "server-node-01", Format: "ssh_rfc3339", Interval: 30, Enabled: true}, "admin", "qa-create", "qa-source-01")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var workers sync.WaitGroup
	for _, run := range []func(context.Context, *slog.Logger){service.Run, analyses.Run, notices.Run} {
		workers.Go(func() { run(ctx, logger) })
	}
	defer func() { cancel(); workers.Wait() }()
	wait := func(stage string, until time.Duration, check func() bool) {
		t.Helper()
		end := time.Now().Add(until)
		for !check() {
			if ctx.Err() != nil || time.Now().After(end) {
				t.Fatalf("等待%s超时", stage)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	wait("空源就绪", 10*time.Second, func() bool {
		state, err := service.Get(ctx, src.ID)
		return err == nil && state.LastSuccess != nil && state.NextOffset == 0
	})
	writeTestFile(t, logFile, raw)
	start := time.Now()
	var hit analysis.Alert
	wait("高危告警", 60*time.Second, func() bool {
		page, err := analyses.Alerts(ctx, analysis.Filter{RuleID: "R-003", Limit: 1})
		if err != nil || page.Total != 1 {
			return false
		}
		hit = page.Items[0]
		return true
	})
	visible := time.Since(start)
	attempts, err := service.Attempts(ctx, src.ID, 10, 0, AttemptFilter{})
	if err != nil || len(attempts.Items) < 2 {
		t.Fatal("采集记录缺失", err)
	}
	batch := attempts.Items[0]
	if batch.BatchID == nil || batch.FinishedAt == nil || batch.Valid != 6 || batch.Consumed != int64(len(raw)) {
		t.Fatal("断点或批次错误")
	}
	tasks, err := analyses.Tasks(ctx, analysis.Filter{DatasetID: *batch.BatchID, Limit: 10})
	if err != nil || len(tasks.Items) != 1 {
		t.Fatal("未产生唯一自动任务", err)
	}
	task := tasks.Items[0]
	if task.Origin != "automatic" || task.Status != "succeeded" || task.NewAlerts != 2 {
		t.Fatal("自动分析结果不符")
	}
	t.Logf("完整行可读 %d 调度 %d 采集事务记录 %d 分析排队 %d 开始 %d 完成 %d 站内可见 %s", start.UnixMicro(), batch.CreatedAt, *batch.FinishedAt, task.CreatedAt, task.StartedAt, task.FinishedAt, visible)
	delivery := func() notify.Delivery {
		page, err := notices.Deliveries(ctx, "", hit.ID, 10, 0)
		if err != nil || len(page.Items) != 1 {
			t.Fatal("通知记录不唯一", err)
		}
		return page.Items[0]
	}
	wait("首次超时", 12*time.Second, func() bool { return delivery().Status == notify.RetryWait })
	evidence, err := analyses.Evidence(ctx, hit.ID, analysis.Filter{Limit: 10})
	if err != nil || len(evidence.Items) != 6 {
		t.Fatal("飞书超时后站内证据不完整", err)
	}
	first := delivery()
	rerun, err := analyses.Create(ctx, "admin", "qa-replay", "qa-replay-key", "", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	wait("重跑", 10*time.Second, func() bool {
		done, err := analyses.Task(ctx, rerun.ID)
		return err == nil && done.Status == "succeeded" && done.ReusedAlerts == 2 && done.NewAlerts == 0
	})
	wait("重试预算耗尽", 235*time.Second, func() bool { return delivery().Status == notify.Dead })
	last := delivery()
	if last.ID != first.ID || last.Attempts != 5 || last.ErrorCode != "TIMEOUT" || last.NextAt != nil {
		t.Fatal("重试预算错误")
	}
	history, err := notices.Attempts(ctx, last.ID, 10, 0)
	if err != nil || len(history.Items) != 5 {
		t.Fatal("尝试历史缺失", err)
	}
	for _, attempt := range history.Items {
		if attempt.ErrorCode != "TIMEOUT" || attempt.FinishedAt == nil {
			t.Fatal("超时记录异常")
		}
		t.Logf("投递 %d 开始 %d 结束 %d", attempt.Number, attempt.StartedAt, *attempt.FinishedAt)
	}
}
