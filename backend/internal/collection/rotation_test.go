package collection

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 在重新打开日志核对锚点的瞬间切换代次，避免用休眠猜测并发时序。
type rotateOnReopen struct {
	remoteReader
	logPath string
	opens   int
	rotate  func()
}

func (r *rotateOnReopen) OpenRegular(name string) (remoteFile, error) {
	if name == r.logPath {
		r.opens++
		if r.opens == 2 {
			r.rotate()
		}
	}
	return r.remoteReader.OpenRegular(name)
}

func TestSFTPRotationPreservesCursorAndEvidence(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	logfile := filepath.Join(dir, "ssh.log")
	generation := filepath.Join(dir, "generation")
	s, _, config := setupSFTPCollection(t, dir, logfile, generation)
	now := time.Date(2026, 11, 26, 3, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	input := Input{Name: "server-node-01", Format: "ssh_rfc3339", Interval: 30, Enabled: true}
	source, err := s.Create(ctx, config.Ref, input, "admin", "create", "rotation-create")
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	run := func() Attempt {
		t.Helper()
		now = now.Add(30 * time.Second)
		j, err := s.claim(ctx)
		if err != nil || j.Source.ID != source.ID || j.Attempt.Kind != "scheduled" {
			t.Fatal("未领取预期的定时采集", j.Attempt, err)
		}
		s.execute(ctx, j, logger)
		a, err := s.Attempt(ctx, source.ID, j.Attempt.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	if len(lines) != 6 || len(lines[5]) != 0 {
		t.Fatal("轮转夹具必须包含五条完整日志")
	}
	prefix := bytes.Join(lines[:4], nil)
	writeTestFile(t, logfile, prefix)
	first := run()
	if first.Status != "succeeded" || first.BatchID == nil || first.Valid != 4 {
		t.Fatal(first)
	}
	before, err := s.Get(ctx, source.ID)
	if err != nil || before.LastSuccess == nil || before.NextOffset != int64(len(prefix)) {
		t.Fatal(before, err)
	}
	expectFailure := func(code string) {
		t.Helper()
		a := run()
		if a.Status != "failed" || a.Error == nil || a.Error.Code != code || a.BatchID != nil || a.Consumed != 0 {
			t.Fatalf("预期 %s，实际状态 %s，错误 %+v，已消费 %d 字节", code, a.Status, a.Error, a.Consumed)
		}
		after, err := s.Get(ctx, source.ID)
		if err != nil || after.Health != "failed" || after.Generation != before.Generation || after.NextOffset != before.NextOffset ||
			after.NextLine != before.NextLine || after.anchor != before.anchor || after.LastSuccess == nil || *after.LastSuccess != *before.LastSuccess {
			t.Fatal("失败改变了原断点或最后成功时间", after, err)
		}
		var batches, intents int
		if err := s.db.QueryRow(`SELECT (SELECT count(*) FROM collection_batches), (SELECT count(*) FROM analysis_intents)`).
			Scan(&batches, &intents); err != nil || batches != 1 || intents != 1 {
			t.Fatal("失败不应新增批次或自动意图", batches, intents, err)
		}
	}

	if err := os.Rename(logfile, logfile+".old"); err != nil {
		t.Fatal(err)
	}
	expectFailure("SOURCE_FILE_UNAVAILABLE")
	writeTestFile(t, logfile, bytes.Replace(prefix, []byte("49101"), []byte("49109"), 1))
	expectFailure("SOURCE_CURSOR_MISMATCH")
	line, err := s.datasets.RawLine(ctx, *first.BatchID, 1)
	if err != nil || line.Text != string(lines[0]) {
		t.Fatal("源文件更换后原始证据发生变化", line, err)
	}

	// 两次读到的日志内容相同，单靠文件长度和锚点无法发现换代。
	writeTestFile(t, logfile, raw)
	dial := s.dial
	s.dial = func(ctx context.Context, e entry) (remoteReader, error) {
		reader, err := dial(ctx, e)
		if err != nil {
			return nil, err
		}
		return &rotateOnReopen{remoteReader: reader, logPath: e.LogPath, rotate: func() {
			writeTestFile(t, generation, []byte("synthetic-2\n"))
		}}, nil
	}
	expectFailure("SOURCE_GENERATION_CHANGED")
	s.dial = dial

	writeTestFile(t, generation, []byte("synthetic-1\n"))
	resumed := run()
	if resumed.Status != "succeeded" || resumed.BatchID == nil || resumed.Valid != 1 || resumed.Consumed != int64(len(lines[4])) {
		t.Fatal(resumed)
	}
	last, err := s.datasets.RawLine(ctx, *resumed.BatchID, 5)
	if err != nil || last.ByteOffset != before.NextOffset || last.Text != string(lines[4]) {
		t.Fatal(last, err)
	}
	if empty := run(); empty.Status != "succeeded" || empty.BatchID != nil || empty.Consumed != 0 {
		t.Fatal("空读重复消费", empty)
	}
}
