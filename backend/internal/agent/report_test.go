package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// 回环模型刻意对已查事实表示不确定。能否说明事件经过，取决于真实观察和引用校验。
func TestInvestigationSummary(t *testing.T) {
	for _, tc := range []struct {
		name, variant, goal, mode, status, decision string
		want                                        []string
	}{
		{"失败后成功", "A", "related", "later_success", "succeeded", "later_success", []string{"5 次", "11 秒后", "登录成功", "账户持有人", "未经授权"}},
		{"成功本身触发告警", "A", "related", "after", "succeeded", "related", []string{"失败", "登录成功", "账户持有人"}},
		{"只查到告警当时", "B", "related", "later_success", "inconclusive", "no_success_in_scope", []string{"失败", "日志止于", "15 分钟", "补充", "原补录批次"}},
		{"查询时间已过", "观察期结束", "related", "later_success", "succeeded", "no_success_in_scope", []string{"未发现", "15 分钟", "日志连续", "自动任务"}},
		{"只解释本次命中", "A", "explain", "", "succeeded", "explained", []string{"5 分钟", "5 次", "失败", "自动任务"}},
		{"网站访问", "HTTP", "related", "after", "succeeded", "related", []string{"20 个不同路径", "404", "200", "链接"}},
		{"只查触发账户", "多账户", "related", "later_success", "inconclusive", "no_success_in_scope", []string{"5 个不同账户", "告警后 5 秒", "逐一", "触发告警的账户"}},
		{"无效账户登录", "无效账户", "explain", "", "succeeded", "explained", []string{"使用了无效账户", "过期配置"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, id := fixture(t, tc.variant)
			if tc.name == "成功本身触发告警" {
				must(t, s.db.QueryRow("SELECT id FROM alerts WHERE rule_id='R-003'").Scan(&id))
			}
			s.model = script(func(_ context.Context, msgs []message) (call, error) {
				var initial struct{ Alert string }
				if err := json.Unmarshal([]byte(msgs[1].Content), &initial); err != nil {
					return call{}, err
				}
				round := len(msgs) / 2
				name := "list_evidence"
				args := object{"alert": initial.Alert, "purpose": "核对事件", "offset": 0}
				switch {
				case round == 1:
					name = "get_rule_version"
					delete(args, "offset")
				case round == 2:
				case round == 3 && tc.mode != "":
					if tc.variant == "HTTP" {
						var obs struct {
							Data struct {
								Kind   string `json:"trigger_kind"`
								Offset int    `json:"trigger_offset"`
							}
						}
						if json.Unmarshal([]byte(msgs[len(msgs)-1].Content), &obs) != nil || obs.Data.Kind != "http.access" || obs.Data.Offset != 20 {
							t.Error("21 条 HTTP 证据应提示触发事件在第三页")
						}
					}
					name = "search_context_events"
					args["mode"] = tc.mode
				default:
					name = "finish_investigation"
					args = object{"purpose": "提交报告", "decision": "inconclusive", "refs": []string{initial.Alert}, "hypothesis": "暂无法判断", "check": "复核规则与业务基线"}
				}
				return call{fmt.Sprint(round), "function", function{name, encoded(args)}}, nil
			})
			startWorker(t, s)
			r, err := s.Start(t.Context(), "analyst", "test", "summary-test", id, tc.goal)
			must(t, err)
			r = waitRun(t, s, r.ID)
			if r.Status != tc.status || r.Report == nil || r.Report.Decision != tc.decision || r.Report.Partial {
				t.Fatal(r.Status, r.Reason, r.Report)
			}
			t.Log(r.Reason, r.Report.Draft)
			for _, word := range tc.want {
				if !strings.Contains(r.Report.Draft, word) {
					t.Errorf("草稿缺少 %q", word)
				}
			}
			for _, word := range []string{"证据不足", "已入侵", "192.0.2.", "ops", "lab-gateway", "course-web", "images/", "E_foreign"} {
				if strings.Contains(encoded(r.Report), word) {
					t.Errorf("报告不应出现 %q", word)
				}
			}
			if tc.goal == "explain" && strings.Contains(r.Report.Draft, "11 秒") {
				t.Error("解释目标越界")
			}
			if len(r.Report.Refs) < 3 || !strings.Contains(r.Report.Draft, r.Report.Check) {
				t.Error("缺少已查引用或处置建议")
			}
		})
	}
}

func TestInvestigationInconclusiveGuards(t *testing.T) {
	s, _, id := fixture(t, "A")
	m := newMemory(s.analysis, id)
	args := arguments{Alert: m.root, Offset: new(int)}
	_, _, err := m.query(t.Context(), "list_evidence", args)
	must(t, err)
	a := arguments{Decision: "inconclusive", Refs: []string{m.root}}
	if r, problem := m.finish("related", a, true); r != nil || !strings.Contains(problem, "later_success") {
		t.Fatalf("尚可查证时应提示查后续登录，得到 %v 和 %q", r, problem)
	}
	if r, _ := m.finish("related", a, false); r == nil || r.Decision != "inconclusive" || r.Impact != "" {
		t.Fatalf("未查后续不能推断成功或失败，得到 %v", r)
	}
	args.Mode = "later_success"
	_, _, err = m.query(t.Context(), "search_context_events", args)
	must(t, err)
	m.facts["Q_empty"] = &Fact{Scope: &coverage{Mode: "later_success"}}
	for _, refs := range [][]string{{"E_foreign"}, {m.root, m.root}, {m.root, "Q_empty"}} {
		a.Refs = refs
		if r, problem := m.finish("related", a, false); r != nil || problem == "" {
			t.Errorf("不能用已有成功记录掩盖错误或矛盾引用 %v", refs)
		}
	}
	for _, c := range []coverage{{Mode: "later_success", Offset: 10}, {Mode: "later_success", More: true}, {Mode: "after"}} {
		if c.emptySuccess() {
			t.Fatalf("不符合范围的空页 %v", c)
		}
	}
}
