package analysis

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
)

func TestPublicationRejectsAmbiguousEvidence(t *testing.T) {
	for _, key := range []string{"evidence", "EVIDENCE"} {
		t.Run(key, func(t *testing.T) {
			s, datasets, store := setup(t)
			d := importSSH(t, datasets, "ssh_r001_hit.log")
			// 前一个数组交换两条引用，后一个保留原值。两组 ID 均满足外键及唯一约束。
			if _, err := store.DB.Exec(`CREATE TRIGGER ambiguous_ref AFTER INSERT ON task_findings BEGIN
				UPDATE task_findings SET payload_json='{"evidence":' || json_set(NEW.payload_json->'$.evidence',
					'$[0].event_id',NEW.payload_json->>'$.evidence[1].event_id',
					'$[1].event_id',NEW.payload_json->>'$.evidence[0].event_id') || ',' ||
					replace(substr(NEW.payload_json,2), '"evidence":', '"` + key + `":')
				WHERE task_id=NEW.task_id AND fingerprint=NEW.fingerprint; END`); err != nil {
				t.Fatal(err)
			}
			if worked, err := s.processNext(t.Context()); !worked || !errors.Is(err, errInconsistent) {
				t.Errorf("暂存证据含歧义字段却未被拒绝 %v %v", worked, err)
			}
			page, err := s.Tasks(t.Context(), Filter{Limit: 1, DatasetID: d.ID})
			if err != nil || len(page.Items) != 1 || page.Items[0].ErrorCode != "RESULT_INCONSISTENT" {
				t.Fatal("未保留明确的失败原因", err)
			}
			for _, table := range []string{"alerts", "alert_evidence", "task_alerts", "notification_deliveries"} {
				if count(t, store, table) != 0 {
					t.Fatalf("%s 存在部分发布", table)
				}
			}
		})
	}
}

func TestPublicationRejectsSkippedWrites(t *testing.T) {
	for _, target := range []string{"notification_deliveries", "task_alerts", "audit_logs", "analysis_tasks"} {
		t.Run(target, func(t *testing.T) {
			s, datasets, store := setup(t)
			ctx := t.Context()
			publishFixture(t, s, "R-003", 1)
			if _, err := store.DB.Exec(`INSERT INTO notification_configs(revision,enabled,sealed,has_webhook,has_secret,public_origin) VALUES(1,1,X'00',1,0,'')`); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
			if err != nil {
				t.Fatal(err)
			}
			finish := bytes.Replace(bytes.SplitAfter(raw, []byte{'\n'})[4], []byte("Failed password"), []byte("Accepted password"), 1)
			if _, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, append(raw, finish...), "admin", "skip"); err != nil {
				t.Fatal(err)
			}
			operation := "INSERT ON " + target
			switch target {
			case "audit_logs":
				operation += " WHEN NEW.action='analysis.succeeded'"
			case "analysis_tasks":
				operation = "UPDATE ON analysis_tasks WHEN NEW.status='succeeded'"
			}
			if _, err := store.DB.Exec("CREATE TRIGGER skip_write BEFORE " + operation + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			if worked, err := s.processNext(ctx); err == nil || !worked {
				t.Fatal("发布少写未报告", err)
			}
			for _, table := range []string{"alerts", "alert_evidence", "task_alerts", "notification_deliveries"} {
				if count(t, store, table) != 0 {
					t.Fatalf("%s 存在部分发布", table)
				}
			}
			var status string
			if err := store.DB.QueryRow("SELECT status FROM analysis_tasks").Scan(&status); err != nil || status != "failed" {
				t.Fatal(status, err)
			}
		})
	}
}

func TestOutboxPublicationRollbackAndReplay(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	publishFixture(t, s, "R-003", 1)
	if _, err := store.DB.Exec(`INSERT INTO notification_configs(revision,enabled,sealed,has_webhook,has_secret,public_origin) VALUES(1,1,X'00',1,0,'https://netsentinel.example');
		CREATE TRIGGER reject_outbox BEFORE INSERT ON notification_deliveries BEGIN SELECT RAISE(ABORT,'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../testdata/logs/ssh_r001_hit.log")
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(raw, []byte{'\n'})
	finish := bytes.Replace(lines[4], []byte("Failed password"), []byte("Accepted password"), 1)
	finish = bytes.Replace(finish, []byte("10:04:00"), []byte("10:05:00"), 1)
	input, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, append(raw, finish...), "admin", "outbox-import")
	if err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err == nil {
		t.Fatal("Outbox 写入故障未使任务失败", worked, err)
	}
	page, err := s.Tasks(ctx, Filter{Limit: 10, DatasetID: input.Dataset.ID})
	if err != nil || len(page.Items) != 1 || page.Items[0].Status != "failed" || page.Items[0].ErrorCode != "RESULT_COMMIT_FAILED" {
		t.Fatal(page, err)
	}
	for _, table := range []string{"alerts", "alert_evidence", "task_alerts", "notification_deliveries"} {
		if count(t, store, table) != 0 {
			t.Fatalf("%s 留下部分结果", table)
		}
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_outbox`); err != nil {
		t.Fatal(err)
	}
	rerun := func(taskID, key string) Task {
		t.Helper()
		task, err := s.Create(ctx, "analyst", key, key, "", taskID)
		if err != nil {
			t.Fatal(err)
		}
		if worked, err := s.processNext(ctx); !worked || err != nil {
			t.Fatal(worked, err)
		}
		task, err = s.Task(ctx, task.ID)
		if err != nil || task.Status != "succeeded" {
			t.Fatal(task, err)
		}
		return task
	}
	success := rerun(page.Items[0].ID, "outbox-recover")
	if success.NewAlerts != 2 || count(t, store, "notification_deliveries") != 1 {
		t.Fatal("只有新高危告警应入队")
	}
	var id, alertID, msg, ruleID string
	var version int64
	if err := store.DB.QueryRow(`SELECT n.id,a.id,n.message,a.rule_id,n.config_revision FROM notification_deliveries n JOIN alerts a ON n.alert_id=a.id`).
		Scan(&id, &alertID, &msg, &ruleID, &version); err != nil || ruleID != "R-003" || version != 1 ||
		!strings.Contains(msg, "https://netsentinel.example/alerts/") || strings.Contains(msg, "192.0.2.10") || strings.Contains(msg, "Accepted password") {
		t.Fatal("固定消息缺少关联或未脱敏", msg, err)
	}
	// 模拟投递端写回的两种终态。重跑仅复用告警，不能重置投递或丢失站内证据。
	for _, terminal := range []string{"dead", "sent"} {
		if _, err := store.DB.Exec(`UPDATE notification_deliveries SET status=?,next_at=NULL WHERE id=?`, terminal, id); err != nil {
			t.Fatal(err)
		}
		replay := rerun(success.ID, "outbox-replay-"+terminal)
		if replay.NewAlerts != 0 || replay.ReusedAlerts != 2 || count(t, store, "notification_deliveries") != 1 {
			t.Fatal("重跑不得产生新的 Outbox", replay)
		}
		var status string
		if err := store.DB.QueryRow(`SELECT status FROM notification_deliveries WHERE id=?`, id).Scan(&status); err != nil || status != terminal {
			t.Fatal("重跑改变了原投递状态", status, err)
		}
		evidence, err := s.Evidence(ctx, alertID, Filter{Limit: 10})
		if err != nil || len(evidence.Items) != 6 || count(t, store, "alerts") != 2 {
			t.Fatal("投递终态影响站内告警或证据", terminal, len(evidence.Items), err)
		}
	}
	if _, err := store.DB.Exec(`INSERT INTO notification_configs(revision,enabled,sealed,has_webhook,has_secret,public_origin) VALUES(2,0,X'00',1,0,'')`); err != nil {
		t.Fatal(err)
	}
	newInput := bytes.ReplaceAll(append(raw, finish...), []byte("2026-11-26"), []byte("2026-11-27"))
	if _, err := datasets.Import(ctx, dataset.Input{Format: "ssh_rfc3339", SourceHost: "server-node-01"}, newInput, "admin", "paused-import"); err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	if count(t, store, "alerts") != 4 || count(t, store, "notification_deliveries") != 1 {
		t.Fatal("停用通知应保留新站内告警且不增加投递")
	}
}

func TestNotificationScopeOnPublication(t *testing.T) {
	for _, tc := range []struct {
		level, kind string
		want        int
	}{
		{"medium", "count", 1}, {"medium", "sequence", 0}, {"low", "count", 0},
	} {
		t.Run(tc.level+tc.kind, func(t *testing.T) {
			s, datasets, store := setup(t)
			for i, scope := range [][2]string{{"medium", "count"}, {tc.level, tc.kind}} {
				if _, err := store.DB.Exec(`INSERT INTO notification_configs(revision,enabled,sealed,has_webhook,has_secret,public_origin,severities,detection_types)
 VALUES(?,1,X'00',1,0,'',json_array(?),json_array(?))`, i+1, scope[0], scope[1]); err != nil {
					t.Fatal(err)
				}
			}
			importSSH(t, datasets, "ssh_r001_hit.log")
			if worked, err := s.processNext(t.Context()); !worked || err != nil {
				t.Fatal(worked, err)
			}
			if count(t, store, "alerts") != 1 || count(t, store, "notification_deliveries") != tc.want {
				t.Fatal("范围未按最新版本生效")
			}
			if tc.want == 1 {
				var message string
				if err := store.DB.QueryRow("SELECT message FROM notification_deliveries WHERE config_revision=2").Scan(&message); err != nil || !strings.Contains(message, "【中危告警】") || !strings.Contains(message, "匹配 5 次") || !strings.Contains(message, "告警 ID：") {
					t.Fatal(message, err)
				}
			}
		})
	}
}
