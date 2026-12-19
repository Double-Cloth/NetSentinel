package analysis

import "testing"

// 固定同一触发微秒，另有大量无关联的历史告警。查询必须先按任务筛选再分页。
func taskAlertFixture(t testing.TB) *Service {
	t.Helper()
	s, _, store := setup(t)
	_, err := store.DB.Exec(`INSERT INTO datasets(id,digest,format,source_host,parser_version,year,timezone,status,total_lines,valid_lines,ignored_lines,error_lines,created_at)
		VALUES('input',hex(zeroblob(32)),'ssh_rfc3339','fixture','1',2026,'UTC','ready',1,1,0,0,0);
		INSERT INTO analysis_tasks(id,dataset_id,origin,created_at,request_id,snapshot_json,snapshot_hash,total_events)
		VALUES('many','input','automatic',1,'a','{}',hex(zeroblob(32)),1),('one','input','manual',2,'b','{}',hex(zeroblob(32)),1);
		WITH RECURSIVE n(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM n WHERE i<10000)
		INSERT INTO alerts(id,fingerprint,result_digest,dataset_id,rule_id,rule_version,severity,trigger_time_us,payload_json,created_at)
		SELECT printf('%05d',i),printf('%064d',i),hex(zeroblob(32)),'input','R-001',1,'medium',1,
		'{"rule_id":"R-001","rule_version":1,"severity":"medium","trigger_time_us":1,"group_values":[]}',1 FROM n;
		INSERT INTO task_alerts SELECT 'many',id,1 FROM alerts WHERE id>'08000';
		INSERT INTO task_alerts VALUES('one','10000',0)`)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTaskAlertPaging(t *testing.T) {
	s := taskAlertFixture(t)
	for _, tc := range []struct {
		id                  string
		offset, total, size int
		first               string
	}{
		{"many", 0, 2000, 25, "08001"}, {"many", 25, 2000, 25, "08026"},
		{"many", 1999, 2000, 1, "10000"}, {"many", 2000, 2000, 0, ""},
		{"one", 0, 1, 1, "10000"}, {"missing", 0, 0, 0, ""},
	} {
		f := Filter{Limit: 25, Offset: tc.offset, TaskID: tc.id, FromUS: new(int64(1)), ToUS: new(int64(1))}
		full, err := s.Alerts(t.Context(), f)
		if err != nil || full.Total != tc.total || len(full.Items) != tc.size || full.HasMore != (tc.offset+25 < tc.total) {
			t.Fatal(tc, err, full.Total, len(full.Items), full.HasMore)
		}
		summary, err := s.AlertSummaries(t.Context(), f)
		if err != nil || summary.Total != full.Total || len(summary.Items) != tc.size || summary.HasMore != full.HasMore {
			t.Fatal(tc, err)
		}
		for i, item := range full.Items {
			if item.ID != summary.Items[i].ID || (i == 0 && item.ID != tc.first) || (i > 0 && item.ID <= full.Items[i-1].ID) {
				t.Fatal(tc, i, item.ID)
			}
		}
	}
}

func BenchmarkTaskAlerts(b *testing.B) {
	s := taskAlertFixture(b)
	for _, tc := range []struct {
		name, id      string
		offset, total int
	}{
		{"empty", "missing", 0, 0}, {"single", "one", 0, 1},
		{"first", "many", 0, 2000}, {"deep", "many", 1975, 2000},
	} {
		b.Run(tc.name, func(b *testing.B) {
			for b.Loop() {
				page, err := s.AlertSummaries(b.Context(), Filter{Limit: 25, Offset: tc.offset, TaskID: tc.id})
				if err != nil || page.Total != tc.total || len(page.Items) != min(25, tc.total) {
					b.Fatal(err, page.Total, len(page.Items))
				}
			}
		})
	}
}
