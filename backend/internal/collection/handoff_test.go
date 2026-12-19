package collection

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
)

func TestHandoffSyntax(t *testing.T) {
	hash := digest(nil)
	for _, raw := range []string{
		"handoff-v1 b b 0 " + hash, "handoff-v1 b a 00 " + hash, "handoff-v1 b a -1 " + hash,
		"handoff-v1 b a 9223372036854775808 " + hash, "handoff-v1 b a 0 " + hash[:63],
		"handoff-v1 b a 0 " + hash + "\n\n", "handoff-v1 ../b a 0 " + hash,
	} {
		if _, err := parseMarker([]byte(raw), true); err == nil {
			t.Fatalf("未拒绝 %q", raw)
		}
	}
	if _, err := parseMarker([]byte("handoff-v1 b a 0 "+hash), false); err == nil {
		t.Fatal("默认配置必须拒绝交接")
	}
}

func TestScheduledGenerationHandoff(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	logfile, marker := filepath.Join(dir, "ssh.log"), filepath.Join(dir, "generation")
	s, analyses, config := setupSFTPCollection(t, dir, logfile, marker)
	config.AllowHandoff = true
	manifest, err := json.Marshal([]entry{config})
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "sources.json"), manifest)
	now := time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	source, err := s.Create(ctx, config.Ref, Input{Name: "server-node-01", Format: "ssh_rfc3339", Interval: 30, Enabled: true}, "admin", "create", "handoff-create")
	if err != nil {
		t.Fatal(err)
	}
	restart := func() {
		t.Helper()
		s, err = NewService(s.db, s.datasets, dir, "")
		if err != nil {
			t.Fatal(err)
		}
		s.now = func() time.Time { return now }
		if err := s.Recover(ctx); err != nil {
			t.Fatal(err)
		}
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	run := func(wantCode, generation string, offset int) Attempt {
		t.Helper()
		now = now.Add(30 * time.Second)
		j, err := s.claim(ctx)
		if err != nil || j.Source.ID != source.ID {
			t.Fatal(j.Attempt, err)
		}
		s.execute(ctx, j, logger)
		a, err := s.Attempt(ctx, source.ID, j.Attempt.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if wantCode == "" {
			if a.Status != "succeeded" {
				t.Fatalf("采集失败 %+v", a.Error)
			}
		} else if a.Status != "failed" || a.Error == nil || a.Error.Code != wantCode || a.BatchID != nil {
			t.Fatalf("预期 %s，得到 %s %+v", wantCode, a.Status, a.Error)
		}
		current, err := s.Get(ctx, source.ID)
		if err != nil || current.Generation != generation || current.NextOffset != int64(offset) {
			t.Fatalf("断点不符 %s/%d %v", current.Generation, current.NextOffset, err)
		}
		return a
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	first := bytes.Join(lines[:4], nil)
	writeTestFile(t, logfile, first)
	a := run("", "synthetic-1", len(first))
	if a.BatchID == nil || a.Valid != 4 {
		t.Fatal(a)
	}
	declare := func(next, previous string, old []byte) {
		t.Helper()
		writeTestFile(t, marker, []byte(fmt.Sprintf("handoff-v1 %s %s %d %s\n", next, previous, len(old), digest(old[max(0, len(old)-anchorSize):]))))
	}
	writeTestFile(t, logfile, lines[4])
	declare("g2", "synthetic-1", first)
	run("SOURCE_GENERATION_INVALID", "synthetic-1", len(first))
	restart()
	for _, old := range [][]byte{raw, bytes.Replace(first, []byte("49101"), []byte("49109"), 1)} {
		declare("g2", "synthetic-1", old)
		run("SOURCE_HANDOFF_MISMATCH", "synthetic-1", len(first))
	}
	declare("g2", "synthetic-1", first)
	for _, table := range []string{"collection_generations", "analysis_intents", "audit_logs"} {
		now = now.Add(30 * time.Second)
		if _, err := s.db.Exec(`CREATE TRIGGER abort_handoff BEFORE INSERT ON ` + table +
			` BEGIN SELECT RAISE(ABORT,'synthetic'); END`); err != nil {
			t.Fatal(err)
		}
		j, err := s.claim(ctx)
		if err != nil || j.Attempt.ID == "" {
			t.Fatal("未领取故障注入任务", err)
		}
		if err := s.process(ctx, j); err == nil {
			t.Fatal("故障注入无效", table)
		}
		if _, err := s.db.Exec(`DROP TRIGGER abort_handoff`); err != nil {
			t.Fatal(err)
		}
		restart()
		var generations, batches, intents int
		if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM collection_generations),
			(SELECT count(*) FROM collection_batches),(SELECT count(*) FROM analysis_intents)`).
			Scan(&generations, &batches, &intents); err != nil || generations != 0 || batches != 1 || intents != 1 {
			t.Fatal("交接回滚后残留数据", table, generations, batches, intents, err)
		}
	}
	b := run("", "g2", len(lines[4]))
	if b.BatchID == nil || b.Valid != 1 {
		t.Fatal(b)
	}
	if empty := run("", "g2", len(lines[4])); empty.BatchID != nil || empty.Consumed != 0 {
		t.Fatal("重复交接重置了断点", empty)
	}
	declare("g2", "wrong", first)
	run("SOURCE_HANDOFF_MISMATCH", "g2", len(lines[4]))
	var change string
	if err := s.db.QueryRow(`SELECT change_json FROM audit_logs WHERE json_extract(change_json,'$.generation')='g2'`).Scan(&change); err != nil ||
		!strings.Contains(change, "synthetic-1") || strings.Contains(change, digest(first)) {
		t.Fatal("交接审计缺失或包含锚点", err)
	}
	// 空代次也参与顺序，时间回退不得绕开之前的最后事件。
	declare("g3", "g2", lines[4])
	writeTestFile(t, logfile, nil)
	run("", "g3", 0)
	declare("g4", "g3", nil)
	writeTestFile(t, logfile, lines[0])
	run("SOURCE_EVENT_TIME_REGRESSED", "g3", 0)
	declare("synthetic-1", "g3", nil)
	writeTestFile(t, logfile, lines[4])
	run("SOURCE_HANDOFF_MISMATCH", "g3", 0)
	writeTestFile(t, logfile, nil)
	run("SOURCE_HANDOFF_MISMATCH", "g3", 0)
	declare("g4", "g3", nil)
	writeTestFile(t, logfile, lines[4][:12])
	run("", "g4", 0)
	writeTestFile(t, logfile, lines[4])
	run("", "g4", len(lines[4]))

	// 所有任务在再次轮转后才运行，验证快照只读到各自的截止位置。
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); analyses.Run(runCtx, logger) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tasks, err := analyses.Tasks(ctx, analysis.Filter{Limit: 10})
		if err != nil || len(tasks.Items) != 3 {
			t.Fatal(tasks, err)
		}
		finished := 0
		for _, task := range tasks.Items {
			if task.Status == "failed" || time.Now().After(deadline) {
				t.Fatal("跨代次任务失败或超时", task.Status, task.ErrorCode)
			}
			if task.Status == "succeeded" {
				finished++
			}
		}
		if finished == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	alerts, err := analyses.Alerts(ctx, analysis.Filter{Limit: 10})
	if err != nil || len(alerts.Items) != 1 || alerts.Items[0].Finding.DatasetID != "source-scope-v3:"+source.ID+":g2" {
		t.Fatal(alerts, err)
	}
	evidence, err := analyses.Evidence(ctx, alerts.Items[0].ID, analysis.Filter{Limit: 10})
	if err != nil || len(evidence.Items) != 5 {
		t.Fatal(evidence, err)
	}
	for n, item := range evidence.Items {
		e := item.Event
		id, line := *a.BatchID, int64(n+1)
		if n == 4 {
			id, line = *b.BatchID, 1
		}
		original, err := s.datasets.RawLine(ctx, e.DatasetID, e.RawRef.LineNo)
		if err != nil || e.DatasetID != id || e.RawRef.LineNo != line || original.Text != string(lines[n]) {
			t.Fatalf("第 %d 条证据未能定位到原文 %v", n+1, err)
		}
	}
}
