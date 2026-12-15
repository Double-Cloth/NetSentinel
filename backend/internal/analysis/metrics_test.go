package analysis

import "testing"

func TestMetricsCountExecutionAndDistinctAlerts(t *testing.T) {
	s, datasets, store := setup(t)
	ctx := t.Context()
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	first, err := s.Tasks(ctx, Filter{Limit: 1})
	if err != nil || len(first.Items) != 1 {
		t.Fatal(first, err)
	}
	original := first.Items[0]
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	replay, err := s.Create(ctx, "admin", "metrics", "metrics-replay", "", original.ID)
	if err != nil {
		t.Fatal(err)
	}
	if worked, err := s.processNext(ctx); !worked || err != nil {
		t.Fatal(worked, err)
	}
	// 两次成功分别耗时一秒、三秒，验证吞吐按总时长加权。失败和排队不参与。
	for index, id := range []string{original.ID, replay.ID} {
		if _, err := store.DB.Exec(`UPDATE analysis_tasks SET started_at=created_at,finished_at=created_at+? WHERE id=?`, (1+2*index)*1000000, id); err != nil {
			t.Fatal(err)
		}
	}
	failed, err := s.Create(ctx, "admin", "fail", "metrics-failed", d.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE analysis_tasks SET status='failed',started_at=created_at,finished_at=created_at+1000000 WHERE id=?`, failed.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "admin", "queue", "metrics-queued", d.ID, ""); err != nil {
		t.Fatal(err)
	}
	all, err := s.Summary(ctx, nil, nil)
	if err != nil || all.Datasets != 1 || all.Alerts != 1 || all.Active != 1 || all.RuleHits["R-001"] != 1 || all.Severity["medium"] != 1 ||
		all.Succeeded != 2 || all.Failed != 1 || all.Timed != 2 || all.Events != 10 || all.AverageUS == nil || *all.AverageUS != 2000000 || all.Throughput == nil || *all.Throughput != 2.5 {
		t.Fatal(all, err)
	}
	alerts, err := s.Alerts(ctx, Filter{Limit: 1})
	if err != nil || len(alerts.Items) != 1 {
		t.Fatal(alerts, err)
	}
	a := alerts.Items[0]
	if _, err := store.DB.Exec(`UPDATE alerts SET status='closed',row_version=row_version+1 WHERE id=?`, a.ID); err != nil {
		t.Fatal(err)
	}
	boundary, err := s.Summary(ctx, &a.CreatedAt, &a.CreatedAt)
	if err != nil || boundary.Alerts != 1 || boundary.Active != 0 {
		t.Fatal(boundary, err)
	}
	after := all.GeneratedAt + 1
	empty, err := s.Summary(ctx, &after, nil)
	if err != nil || empty.Timed != 0 || empty.Throughput != nil || empty.AverageUS != nil || empty.Datasets != 0 || empty.Alerts != 0 || len(empty.RuleHits) > 0 {
		t.Fatal(empty, err)
	}
	if _, err := store.DB.Exec(`UPDATE analysis_tasks SET finished_at=started_at WHERE status='succeeded'`); err != nil {
		t.Fatal(err)
	}
	invalid, err := s.Summary(ctx, nil, nil)
	if err != nil || invalid.Succeeded != 2 || invalid.Timed != 0 || invalid.Throughput != nil || invalid.AverageUS != nil {
		t.Fatal(invalid, err)
	}
}
