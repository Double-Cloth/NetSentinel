package analysis

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

const replayLine = "2026-11-26T10:00:00+08:00 server-node-01 sshd[21001]: Failed password for root from 192.0.2.10 port 49101 ssh2\n"

func replaySource(t testing.TB, db *sql.DB, id string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO log_sources(id,source_ref,binding_hash,name,enabled,interval_seconds,format,year,timezone,row_version,file_generation)
		VALUES(?,?,?,'server-node-01',1,30,'ssh_rfc3339',0,'',1,'g1')`, id, id, strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
}

func publishReplayBatch(t testing.TB, datasets *dataset.Service, source, generation string, start, line int64, body []byte) dataset.Dataset {
	t.Helper()
	var published dataset.Dataset
	input := dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}
	batch := dataset.Batch{SourceID: source, Generation: generation, StartOffset: start, EndOffset: start + int64(len(body)), FirstLine: line}
	err := datasets.PublishBatch(t.Context(), input, body, batch, func(_ context.Context, _ *sql.Tx, d dataset.Dataset) error {
		published = d
		return nil
	})
	if err != nil || published.Status != "ready" {
		t.Fatalf("发布第 %d 行开始的批次失败，状态 %s，错误 %v", line, published.Status, err)
	}
	return published
}

func TestTaskInputRange(t *testing.T) {
	s, datasets, store := setup(t)
	replaySource(t, store.DB, "range")
	first := publishReplayBatch(t, datasets, "range", "g1", 0, 1, []byte(replayLine))
	raw := strings.Replace(replayLine, "10:00:00", "10:03:00.000001", 1) + strings.Replace(replayLine, "10:00:00", "10:02:00", 1)
	second := publishReplayBatch(t, datasets, "range", "g1", first.Batch.EndOffset, 2, []byte(raw))
	page, err := s.Tasks(t.Context(), Filter{DatasetID: second.ID, Limit: 1})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	detail, err := s.Task(t.Context(), page.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 26, 2, 2, 0, 0, time.UTC)
	for _, task := range []Task{page.Items[0], detail} {
		if task.SourceHost != "server-node-01" || task.FirstEventUS != start.UnixMicro() || task.LastEventUS != start.Add(time.Minute+time.Microsecond).UnixMicro() {
			t.Fatalf("任务时段应仅覆盖本批次事件，得到 %s %d 至 %d", task.SourceHost, task.FirstEventUS, task.LastEventUS)
		}
	}
}

func TestSourcePrefixPageBoundary(t *testing.T) {
	// 前 96 条不匹配。第 101 行比第 97、99、100 行早，空行只占原行号。
	success := strings.Replace(replayLine, "Failed", "Accepted", 1)
	later := strings.Replace(replayLine, "10:00:00", "10:01:00", 1)
	raw := []byte(strings.Repeat(success, 96) + later + "\n" + later + later + replayLine)
	for _, tc := range []struct {
		finish string
		alerts int
	}{
		{"10:05:00", 1},
		{"10:05:00.000001", 0},
	} {
		t.Run(tc.finish, func(t *testing.T) {
			ctx := t.Context()
			s, datasets, store := setup(t)
			replaySource(t, store.DB, "replay")
			first := publishReplayBatch(t, datasets, "replay", "g1", 0, 1, raw)
			last := []byte(strings.Replace(replayLine, "10:00:00", tc.finish, 1))
			second := publishReplayBatch(t, datasets, "replay", "g1", first.Batch.EndOffset, 102, last)
			for range 2 {
				if worked, err := s.processNext(ctx); !worked || err != nil {
					t.Fatal(worked, err)
				}
			}
			tasks, err := s.Tasks(ctx, Filter{DatasetID: second.ID, Limit: 1})
			if err != nil || len(tasks.Items) != 1 || tasks.Items[0].ProcessedEvents != 101 || tasks.Items[0].NewAlerts != tc.alerts {
				t.Fatal(tasks, err)
			}
			alerts, err := s.Alerts(ctx, Filter{Limit: 10})
			if err != nil || len(alerts.Items) != tc.alerts {
				t.Fatal(alerts, err)
			}
			if tc.alerts == 0 {
				return
			}
			alert := alerts.Items[0]
			evidence, err := s.Evidence(ctx, alert.ID, Filter{Limit: 10})
			if err != nil || len(evidence.Items) != 5 || alert.Finding.TriggerIndex != 101 {
				t.Fatal(evidence, err)
			}
			for n, line := range []int64{101, 97, 99, 100, 102} {
				e := evidence.Items[n].Event
				want := first.ID
				if n == 4 {
					want = second.ID
				}
				if e.Index != int64(97+n) || e.RawRef.LineNo != line || e.DatasetID != want {
					t.Fatalf("第 %d 条证据错位，逻辑序号 %d，原行号 %d，批次 %s", n+1, e.Index, e.RawRef.LineNo, e.DatasetID)
				}
			}
		})
	}
}

func TestSourcePrefixScopeAndQuota(t *testing.T) {
	ctx := t.Context()
	s, datasets, store := setup(t)
	replaySource(t, store.DB, "replay")
	replaySource(t, store.DB, "other")
	success := []byte(strings.Replace(replayLine, "Failed", "Accepted", 1))
	// 同一微秒的事件跨过分页和批次边界，其他来源、代次、后续追加均不得混入。
	first := publishReplayBatch(t, datasets, "replay", "g1", 0, 1, bytes.Repeat(success, 99))
	second := publishReplayBatch(t, datasets, "replay", "g1", first.Batch.EndOffset, 100, bytes.Repeat(success, 2))
	publishReplayBatch(t, datasets, "replay", "g1", second.Batch.EndOffset, 102, success)
	publishReplayBatch(t, datasets, "replay", "g2", 0, 1, success)
	publishReplayBatch(t, datasets, "other", "g1", 0, 1, success)
	tasks, err := s.Tasks(ctx, Filter{DatasetID: second.ID, Limit: 1})
	if err != nil || len(tasks.Items) != 1 {
		t.Fatal(tasks, err)
	}
	task := tasks.Items[0]
	task.Snapshot.Options.MaxEvents = 101
	stats, err := s.execute(ctx, task)
	if err != nil || stats.InputEvents != 101 {
		t.Fatal("恰好达到配额的原快照应成功", stats, err)
	}
	task.Snapshot.Options.MaxEvents = 100
	stats, err = s.execute(ctx, task)
	var runErr *engine.Error
	if !errors.As(err, &runErr) || runErr.Code != "ENGINE_RESOURCE_LIMIT" || stats.InputEvents != 100 {
		t.Fatal("不能将超限截断视为正常结束", stats, err)
	}
}

// 仅计量固定前缀的分页读取、反序列化和逐条核对，建库和发布不计时。
func BenchmarkSourcePrefixReplay(b *testing.B) {
	for _, size := range []int{10000, 100000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			s, datasets, store := setup(b)
			replaySource(b, store.DB, "replay")
			raw := bytes.Repeat([]byte(replayLine), size/4)
			var last dataset.Dataset
			for i := range 4 {
				last = publishReplayBatch(b, datasets, "replay", "g1", int64(i*len(raw)), int64(i*size/4+1), raw)
			}
			scope := &SourceScope{SourceID: last.Batch.SourceID, Generation: last.Batch.Generation, EndOffset: last.Batch.EndOffset}
			wantID := scope.datasetID()
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				iter := storedIterator{service: s, dataset: last.ID, scope: scope, maxEvents: size}
				for n := int64(1); n <= int64(size); n++ {
					e, ok, err := iter.Next(ctx)
					if err != nil || !ok || e.Index != n || e.RawRef.LineNo != n || e.DatasetID != wantID {
						b.Fatalf("第 %d 条事件不一致，逻辑序号 %d，原行号 %d，错误 %v", n, e.Index, e.RawRef.LineNo, err)
					}
				}
				if _, ok, err := iter.Next(ctx); ok || err != nil {
					b.Fatal("固定前缀未正确结束", ok, err)
				}
			}
		})
	}
}
