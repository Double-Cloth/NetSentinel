package analysis

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
)

func TestCrossBatchCountReplayAndLegacyIdentity(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := context.Background()
	if _, err := store.DB.Exec(`INSERT INTO log_sources(id,source_ref,binding_hash,name,enabled,interval_seconds,format,year,timezone,row_version,file_generation)
		VALUES('source-1','synthetic',?,'server-node-01',1,30,'ssh_rfc3339',0,'',1,'generation-1')`, strings.Repeat("0", 64)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	if len(lines) == 6 && len(lines[5]) == 0 {
		lines = lines[:5]
	}
	if len(lines) != 5 {
		t.Fatal("测试夹具必须包含五条完整日志")
	}
	input := dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}
	publish := func(start int64, firstLine int64, body []byte) error {
		return datasets.PublishBatch(ctx, input, body, dataset.Batch{SourceID: "source-1", Generation: "generation-1",
			StartOffset: start, EndOffset: start + int64(len(body)), FirstLine: firstLine},
			func(context.Context, *sql.Tx, dataset.Dataset) error { return nil })
	}
	firstRaw := bytes.Join(lines[:4], nil)
	if err := publish(0, 1, firstRaw); err != nil {
		t.Fatal(err)
	}
	firstOffset := int64(len(firstRaw))
	// 第五条位于窗口右端 t，第一条恰在 t-W 左边界。
	secondRaw := bytes.Replace(lines[4], []byte("10:04:00"), []byte("10:05:00"), 1)
	if err := publish(firstOffset, 5, secondRaw); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if worked, err := s.processNext(ctx); !worked || err != nil {
			t.Fatal(worked, err)
		}
	}
	var firstTask, secondTask, firstDataset, secondDataset string
	rows, err := store.DB.Query(`SELECT t.id,t.dataset_id FROM analysis_tasks t JOIN collection_batches b ON b.dataset_id=t.dataset_id ORDER BY b.start_offset`)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() || rows.Scan(&firstTask, &firstDataset) != nil || !rows.Next() || rows.Scan(&secondTask, &secondDataset) != nil {
		rows.Close()
		t.Fatal("两个批次应各有一个自动任务")
	}
	if rows.Next() || rows.Err() != nil {
		rows.Close()
		t.Fatal("自动任务数量不正确")
	}
	rows.Close()
	first, err := s.Task(ctx, firstTask)
	if err != nil || first.NewAlerts != 0 || first.TotalEvents != 4 {
		t.Fatal(first, err)
	}
	second, err := s.Task(ctx, secondTask)
	if err != nil || second.NewAlerts != 1 || second.TotalEvents != 5 || second.Snapshot.SourceScope == nil {
		t.Fatal(second, err)
	}
	alerts, err := s.Alerts(ctx, Filter{Limit: 10})
	if err != nil || len(alerts.Items) != 1 {
		t.Fatal(alerts, err)
	}
	alert := alerts.Items[0]
	if alert.Finding.ActualCount != 5 || len(alert.Finding.Evidence) != 5 || alert.Finding.DatasetID != "source-scope-v2:source-1:generation-1" {
		t.Fatal(alert)
	}
	var owner string
	if err := store.DB.QueryRow(`SELECT dataset_id FROM alerts WHERE id=?`, alert.ID).Scan(&owner); err != nil || owner != secondDataset {
		t.Fatal(owner, err)
	}
	evidence, err := s.Evidence(ctx, alert.ID, Filter{Limit: 10})
	if err != nil || len(evidence.Items) != 5 || evidence.Items[0].Event.DatasetID != firstDataset || evidence.Items[4].Event.DatasetID != secondDataset {
		t.Fatal(evidence, err)
	}
	lastPage, err := s.Evidence(ctx, alert.ID, Filter{Limit: 1, Offset: 4})
	if err != nil || len(lastPage.Items) != 1 || lastPage.HasMore {
		t.Fatal(lastPage, err)
	}
	trigger := lastPage.Items[0].Event
	if trigger.ID != alert.Finding.TriggerEventID || trigger.Index != 5 || trigger.Index != alert.Finding.TriggerIndex {
		t.Fatalf("末页证据事件 %s 的编号为 %d，告警触发编号为 %d", trigger.ID, trigger.Index, alert.Finding.TriggerIndex)
	}
	original, err := datasets.Events(ctx, secondDataset, dataset.Filter{Limit: 1})
	if err != nil || len(original.Items) != 1 || original.Items[0].Index != 1 || original.Items[0].ID != trigger.ID || original.Items[0].RawRef != trigger.RawRef || trigger.DatasetID != secondDataset {
		t.Fatal(original, trigger, err)
	}
	if _, err := store.DB.Exec(`UPDATE alerts SET status='false_positive',assignee_id='analyst',row_version=row_version+1 WHERE id=?`, alert.ID); err != nil {
		t.Fatal(err)
	}
	thirdRaw := bytes.Replace(secondRaw, []byte("10:05:00"), []byte("10:11:00"), 1)
	if err := publish(firstOffset+int64(len(secondRaw)), 6, thirdRaw); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	run, err := s.Create(ctx, "analyst", "cross-batch-rerun", "cross-batch-rerun-key", "", secondTask)
	if err != nil || run.SnapshotHash != second.SnapshotHash {
		t.Fatal(run, err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	run, err = s.Task(ctx, run.ID)
	if err != nil || run.NewAlerts != 0 || run.ReusedAlerts != 1 || count(t, store, "alerts") != 1 {
		t.Fatal(run, err)
	}
	after, err := s.Alert(ctx, alert.ID)
	if err != nil || after.Status != "false_positive" || after.AssigneeID != "analyst" || after.Finding.ResultDigest != alert.Finding.ResultDigest {
		t.Fatal(after, err)
	}
	manual, err := s.Create(ctx, "analyst", "cross-batch-manual", "cross-batch-manual-key", secondDataset, "", RuleRef{"R-001", 1})
	if err != nil || manual.TotalEvents != 5 || manual.Snapshot.SourceScope == nil {
		t.Fatal(manual, err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	manual, err = s.Task(ctx, manual.ID)
	if err != nil || manual.NewAlerts != 0 || manual.ReusedAlerts != 1 {
		t.Fatal(manual, err)
	}
	late := bytes.Replace(lines[0], []byte("49101"), []byte("49107"), 1)
	if err := publish(firstOffset+int64(len(secondRaw)+len(thirdRaw)), 7, late); !errors.Is(err, ErrEventTimeRegressed) {
		t.Fatal("迟到事件必须回滚批次和断点", err)
	}
	if count(t, store, "collection_batches") != 3 || count(t, store, "analysis_tasks") != 5 {
		t.Fatal("迟到批次泄露")
	}
}

func TestCrossBatchDistinctAndSequence(t *testing.T) {
	testCrossBatchDistinctAndSequence(t, false)
}

func TestCrossGenerationDistinctAndSequence(t *testing.T) {
	testCrossBatchDistinctAndSequence(t, true)
}

func testCrossBatchDistinctAndSequence(t *testing.T, rotated bool) {
	nextBatch := func(t *testing.T, db *sql.DB, source string, first []byte, line int64) (string, int64, int64) {
		t.Helper()
		if !rotated {
			return "generation-1", int64(len(first)), line
		}
		if _, err := db.Exec(`INSERT INTO collection_generations VALUES
			(?,'generation-1',0,NULL,NULL,NULL),(?,'generation-2',1,'generation-1',?,?)`,
			source, source, len(first), hash(first)); err != nil {
			t.Fatal(err)
		}
		return "generation-2", 0, 1
	}
	for _, tc := range []struct {
		name    string
		elapsed time.Duration
		want    int
	}{
		{"Distinct", time.Minute, 1},
		{"DistinctExpired", time.Minute + time.Microsecond, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, datasets, store := setup(t)
			ctx := context.Background()
			publishFixture(t, s, "R-002", 1)
			if _, err := store.DB.Exec(`INSERT INTO log_sources(id,source_ref,binding_hash,name,enabled,interval_seconds,format,year,timezone,row_version,file_generation)
			VALUES('nginx-source','synthetic',?,'web-node-01',1,30,'nginx_json_v1',0,'',1,'generation-1')`, strings.Repeat("0", 64)); err != nil {
				t.Fatal(err)
			}
			var first, second []byte
			base := time.Date(2026, 11, 26, 2, 0, 0, 0, time.UTC)
			for i := range 20 {
				elapsed := time.Duration(i) * time.Second
				if i == 19 {
					elapsed = tc.elapsed
				}
				line := fmt.Sprintf(`{"time_iso8601":%q,"remote_addr":"192.0.2.20","request_method":"GET","request_uri":"/probe/%02d","status":404,"body_bytes_sent":0}`+"\n",
					base.Add(elapsed).Format(time.RFC3339Nano), i)
				if i < 19 {
					first = append(first, line...)
				} else {
					second = append(second, line...)
				}
			}
			input := dataset.Input{Format: "nginx_json_v1", SourceHost: "web-node-01"}
			for index, body := range [][]byte{first, second} {
				generation, start, line := "generation-1", int64(0), int64(1)
				if index == 1 {
					generation, start, line = nextBatch(t, store.DB, "nginx-source", first, 20)
				}
				if err := datasets.PublishBatch(ctx, input, body, dataset.Batch{SourceID: "nginx-source", Generation: generation,
					StartOffset: start, EndOffset: start + int64(len(body)), FirstLine: line},
					func(context.Context, *sql.Tx, dataset.Dataset) error { return nil }); err != nil {
					t.Fatal(err)
				}
			}
			for range 2 {
				if worked, err := s.processNext(ctx); !worked || err != nil {
					t.Fatal(worked, err)
				}
			}
			alerts, err := s.Alerts(ctx, Filter{Limit: 10})
			if err != nil || len(alerts.Items) != tc.want {
				t.Fatal(alerts, err)
			}
			if tc.want == 1 && (alerts.Items[0].Finding.RuleID != "R-002" || alerts.Items[0].Finding.ActualDistinct != 20 || len(alerts.Items[0].Finding.Evidence) != 20) {
				t.Fatal(alerts, err)
			}
		})
	}

	t.Run("Sequence", func(t *testing.T) {
		s, datasets, store := setup(t)
		ctx := context.Background()
		publishFixture(t, s, "R-003", 1)
		if _, err := store.DB.Exec(`INSERT INTO notification_configs(revision,enabled,sealed,has_webhook,has_secret,public_origin) VALUES(1,1,X'00',1,0,'')`); err != nil {
			t.Fatal(err)
		}
		if _, err := store.DB.Exec(`INSERT INTO log_sources(id,source_ref,binding_hash,name,enabled,interval_seconds,format,year,timezone,row_version,file_generation)
			VALUES('ssh-source','synthetic',?,'server-node-01',1,30,'ssh_rfc3339',0,'',1,'generation-1')`, strings.Repeat("0", 64)); err != nil {
			t.Fatal(err)
		}
		first, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
		if err != nil {
			t.Fatal(err)
		}
		lines := bytes.SplitAfter(first, []byte{'\n'})
		finish := bytes.Replace(lines[4], []byte("Failed password"), []byte("Accepted password"), 1)
		// 换代时让新文件首行与旧文件末行同微秒，必须先读完旧代次。
		minute := 5
		if rotated {
			minute = 4
		}
		finishTime := fmt.Sprintf("10:%02d:00", minute)
		finish = bytes.Replace(finish, []byte("10:04:00"), []byte(finishTime), 1)
		input := dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}
		generation, start, line := "generation-1", int64(0), int64(1)
		for index, body := range [][]byte{first, finish} {
			if index == 1 {
				generation, start, line = nextBatch(t, store.DB, "ssh-source", first, 6)
			}
			if err := datasets.PublishBatch(ctx, input, body, dataset.Batch{SourceID: "ssh-source", Generation: generation,
				StartOffset: start, EndOffset: start + int64(len(body)), FirstLine: line},
				func(context.Context, *sql.Tx, dataset.Dataset) error { return nil }); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if worked, err := s.processNext(ctx); !worked || err != nil {
				t.Fatal(worked, err)
			}
		}
		alerts, err := s.Alerts(ctx, Filter{Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		var sequenceID, digest string
		for _, alert := range alerts.Items {
			if alert.Finding.RuleID == "R-003" {
				sequenceID = alert.ID
				digest = alert.Finding.ResultDigest
				if alert.Finding.TriggerTimeUS != time.Date(2026, 11, 26, 2, minute, 0, 0, time.UTC).UnixMicro() || len(alert.Finding.Evidence) != 6 {
					t.Fatal(alert)
				}
			}
		}
		if sequenceID == "" {
			t.Fatal("跨批次成功事件没有触发 Sequence")
		}
		// 同一微秒内按输入序号触发的关联告警，不得解释成严格晚于锚点的认证。
		for _, anchor := range alerts.Items {
			if anchor.Finding.RuleID != "R-001" {
				continue
			}
			refs, err := s.Evidence(ctx, anchor.ID, Filter{Limit: 1, Offset: 4})
			if err != nil || len(refs.Items) != 1 {
				t.Fatal(refs, err)
			}
			trigger := refs.Items[0].Event
			related, err := s.InvestigationContext(ctx, anchor, trigger, "related", 0)
			if err != nil || !related.Collected || len(related.Alerts) != 1 || related.Alerts[0] != sequenceID {
				t.Fatal(related, err)
			}
			later, err := s.InvestigationContext(ctx, anchor, trigger, "later_success", 0)
			if err != nil || rotated && len(later.Events) != 0 || !rotated && (len(later.Events) != 1 || later.Events[0].DatasetID == trigger.DatasetID) {
				t.Fatal(later, err)
			}
		}
		var notified string
		if err := store.DB.QueryRow(`SELECT alert_id FROM notification_deliveries`).Scan(&notified); err != nil || notified != sequenceID {
			t.Fatal("跨批次高危告警未关联 Outbox", notified, err)
		}
		evidence, err := s.Evidence(ctx, sequenceID, Filter{Limit: 10})
		if err != nil || len(evidence.Items) != 6 || evidence.Items[0].Event.DatasetID == evidence.Items[5].Event.DatasetID {
			t.Fatal(evidence, err)
		}
		if _, err := s.ActOnAlert(ctx, "admin", "claim", "sequence-claim", sequenceID, Disposition{Action: "claim", RowVersion: 1}); err != nil {
			t.Fatal(err)
		}
		closed, err := s.ActOnAlert(ctx, "admin", "close", "sequence-close", sequenceID, Disposition{Action: "false_positive", Reason: "合成样本", RowVersion: 2})
		if err != nil {
			t.Fatal(err)
		}
		secondDataset := evidence.Items[5].Event.DatasetID
		var secondTask string
		if err := store.DB.QueryRow(`SELECT id FROM analysis_tasks WHERE dataset_id=?`, secondDataset).Scan(&secondTask); err != nil {
			t.Fatal(err)
		}
		repeatedFinish := bytes.Replace(finish, []byte(finishTime), []byte("10:06:00"), 1)
		start += int64(len(finish))
		if err := datasets.PublishBatch(ctx, input, repeatedFinish, dataset.Batch{SourceID: "ssh-source", Generation: generation,
			StartOffset: start, EndOffset: start + int64(len(repeatedFinish)), FirstLine: line + 1},
			func(context.Context, *sql.Tx, dataset.Dataset) error { return nil }); err != nil {
			t.Fatal(err)
		}
		if worked, err := s.processNext(ctx); !worked || err != nil {
			t.Fatal(worked, err)
		}
		rerun, err := s.Create(ctx, "analyst", "sequence-rerun", "sequence-rerun-key", "", secondTask)
		if err != nil {
			t.Fatal(err)
		}
		if worked, err := s.processNext(ctx); !worked || err != nil {
			t.Fatal(worked, err)
		}
		rerun, err = s.Task(ctx, rerun.ID)
		if err != nil || rerun.NewAlerts != 0 || rerun.ReusedAlerts != 1 || count(t, store, "alerts") != 2 ||
			count(t, store, "notification_deliveries") != 1 {
			t.Fatal(rerun, err)
		}
		manual, err := s.Create(ctx, "admin", "manual", "sequence-manual", secondDataset, "", RuleRef{"R-003", 1})
		if err != nil || manual.TotalEvents != 6 || manual.Snapshot.OrderingVersion != rerun.Snapshot.OrderingVersion {
			t.Fatal(manual, err)
		}
		if worked, err := s.processNext(ctx); !worked || err != nil {
			t.Fatal(worked, err)
		}
		manual, err = s.Task(ctx, manual.ID)
		if err != nil || manual.ReusedAlerts != 1 || manual.NewAlerts != 0 {
			t.Fatal(manual, err)
		}
		after, err := s.Alert(ctx, sequenceID)
		if err != nil || after.Status != "false_positive" || after.AssigneeID != "admin" || after.RowVersion != closed.RowVersion ||
			after.Finding.ResultDigest != digest || count(t, store, "alert_actions") != 2 || count(t, store, "notification_deliveries") != 1 {
			t.Fatal(after, err)
		}
	})
}
