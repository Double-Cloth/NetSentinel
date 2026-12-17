package analysis

import (
	"context"
	"database/sql"
	"math"
	"time"
)

// 时间范围按各对象的创建时间统计。告警以正式记录为准，任务重跑不会增加命中数。
type Summary struct {
	GeneratedAt int64            `json:"generated_at_us"`
	Datasets    int64            `json:"datasets"`
	ErrorLines  int64            `json:"error_lines"`
	Alerts      int64            `json:"alerts"`
	Active      int64            `json:"active"`
	Severity    map[string]int64 `json:"by_severity"`
	RuleHits    map[string]int64 `json:"rule_hits"`
	Succeeded   int64            `json:"succeeded_tasks"`
	Failed      int64            `json:"failed_tasks"`
	Timed       int64            `json:"timed_tasks"`
	Events      int64            `json:"timed_events"`
	AverageUS   *float64         `json:"average_task_us"`
	Throughput  *float64         `json:"events_per_second"`
}

func (s *Service) Summary(ctx context.Context, from, to *int64) (Summary, error) {
	start, end := int64(math.MinInt64), int64(math.MaxInt64)
	if from != nil {
		start = *from
	}
	if to != nil {
		end = *to
	}
	if start > end {
		return Summary{}, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Summary{}, err
	}
	defer tx.Rollback()
	result := Summary{GeneratedAt: time.Now().UnixMicro(), Severity: map[string]int64{}, RuleHits: map[string]int64{}}
	if err := tx.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(error_lines),0) FROM active_datasets
		WHERE created_at BETWEEN ? AND ?`, start, end).Scan(&result.Datasets, &result.ErrorLines); err != nil {
		return Summary{}, err
	}

	// 耗时从领取到完成，剔除无有效时长的历史任务。按总事件数除以总秒数计算吞吐。
	if err := tx.QueryRowContext(ctx, `WITH durations AS (
		SELECT status,processed_events,CASE WHEN status='succeeded' AND started_at>0 AND finished_at>started_at
			THEN finished_at-started_at END elapsed
		FROM analysis_tasks WHERE created_at BETWEEN ? AND ?
	) SELECT count(*) FILTER (WHERE status='succeeded'),count(*) FILTER (WHERE status='failed'),
		count(elapsed),coalesce(sum(processed_events) FILTER (WHERE elapsed IS NOT NULL),0),avg(elapsed),
		total(processed_events) FILTER (WHERE elapsed IS NOT NULL)*1000000.0/nullif(total(elapsed),0)
		FROM durations`, start, end).Scan(&result.Succeeded, &result.Failed, &result.Timed, &result.Events, &result.AverageUS, &result.Throughput); err != nil {
		return Summary{}, err
	}

	rows, err := tx.QueryContext(ctx, `SELECT rule_id,severity,count(*),count(*) FILTER (WHERE status IN ('open','acknowledged'))
		FROM alerts WHERE created_at BETWEEN ? AND ? GROUP BY rule_id,severity`, start, end)
	if err != nil {
		return Summary{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, severity string
		var hits, active int64
		if err := rows.Scan(&id, &severity, &hits, &active); err != nil {
			return Summary{}, err
		}
		result.RuleHits[id] += hits
		result.Severity[severity] += hits
		result.Alerts += hits
		result.Active += active
	}
	if err := rows.Err(); err != nil {
		return Summary{}, err
	}
	return result, tx.Commit()
}
