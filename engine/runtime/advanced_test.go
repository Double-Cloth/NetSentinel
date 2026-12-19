package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

func advancedRule(t testing.TB, id string, change func(map[string]any)) rule.CompiledRule {
	t.Helper()
	raw, err := os.ReadFile("../testdata/rules/" + id + ".json")
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		var object map[string]any
		if err := json.Unmarshal(raw, &object); err != nil {
			t.Fatal(err)
		}
		change(object)
		raw, err = json.Marshal(object)
		if err != nil {
			t.Fatal(err)
		}
	}
	c, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	c, err = rule.Compile(rule.Snapshot{Spec: c.JSON(), Version: 1, SpecHash: c.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func httpEvents(times []int64, paths []string, status int64) []event.Event {
	events := eventsAt(times...)
	for i := range events {
		events[i].Source, events[i].Kind, events[i].User = "nginx", "http.access", nil
		events[i].HTTP = &event.HTTP{Method: "GET", Path: paths[i], Status: status}
	}
	return events
}

func runAdvanced(t *testing.T, c rule.CompiledRule, events []event.Event) ([]finding.Finding, engine.RunStats) {
	t.Helper()
	out := &sink{}
	stats, err := engine.Run(context.Background(), &iterator{events: events}, []rule.CompiledRule{c}, engine.DefaultOptions(), out)
	if err != nil {
		t.Fatal(err)
	}
	return out.results, stats
}

func TestDistinctReferenceCountsAndCycles(t *testing.T) {
	c := advancedRule(t, "R-002", func(m map[string]any) { m["threshold"] = 3 })
	events := httpEvents([]int64{0, 50e6, 55e6, 61e6, 120e6, 121e6}, []string{"/a", "/a", "/b", "/c", "/d", "/e"}, 404)
	results, _ := runAdvanced(t, c, events)
	if len(results) != 2 {
		t.Fatalf("阈值周期错误：%+v", results)
	}
	first := results[0]
	if first.ActualDistinct != 3 || first.ActualCount != 3 || first.TriggerIndex != 4 || len(first.Evidence) != 3 || first.Evidence[0].EventIndex != 2 || !reflect.DeepEqual(first.UniqueValues, []any{"/a", "/b", "/c"}) {
		t.Fatalf("副本过期语义错误：%+v", first)
	}
	if results[1].TriggerIndex != 6 || results[1].Evidence[0].TimeUS != 61e6 {
		t.Fatal("闭合窗口重新进入错误")
	}
	if first.Evidence[0].EventIndex != 2 {
		t.Fatal("后续更新修改了既有证据")
	}
}

func TestDistinctCompleteEvidenceBoundaryAndMissing(t *testing.T) {
	c := advancedRule(t, "R-002", func(m map[string]any) { m["threshold"] = 2 })
	for _, tc := range []struct {
		end  int64
		hits int
	}{{60e6 - 1, 1}, {60e6, 1}, {60e6 + 1, 0}} {
		r, _ := runAdvanced(t, c, httpEvents([]int64{0, 0, tc.end}, []string{"/a", "/a", "/b"}, 404))
		if len(r) != tc.hits {
			t.Fatal("微秒边界错误", tc.end, len(r))
		}
		if len(r) > 0 && (r[0].ActualCount != 3 || len(r[0].Evidence) != 3) {
			t.Fatal("重复值证据不得删除")
		}
	}
	c = advancedRule(t, "R-002", func(m map[string]any) { m["threshold"] = 2; m["distinct_field"] = "http.bytes_sent" })
	events := httpEvents([]int64{0, 1, 2, 3}, []string{"/a", "/b", "/c", "/d"}, 404)
	zero, one := int64(0), int64(1)
	events[2].HTTP.BytesSent, events[3].HTTP.BytesSent = &zero, &one
	r, stats := runAdvanced(t, c, events)
	if len(r) != 1 || r[0].ActualDistinct != 2 || stats.Rules["R-002"].SkippedMissingDistinct != 2 || stats.Rules["R-002"].MatchedEvents != 4 {
		t.Fatalf("缺失与零值错误：%+v %+v", r, stats)
	}
}

func TestSequenceFinishConsumptionAndOrdering(t *testing.T) {
	c := advancedRule(t, "R-003", nil)
	for _, tc := range []struct {
		name     string
		times    []int64
		success  []int
		hits     int
		evidence int
	}{
		{"窗口内一微秒", []int64{0, 60e6, 120e6, 180e6, 240e6, 300e6 - 1}, []int{5}, 1, 6},
		{"闭合边界", []int64{0, 60e6, 120e6, 180e6, 240e6, 300e6}, []int{5}, 1, 6},
		{"超过一微秒", []int64{0, 60e6, 120e6, 180e6, 240e6, 300e6 + 1}, []int{5}, 0, 0},
		{"同时间成功在后", []int64{0, 0, 0, 0, 0, 0}, []int{5}, 1, 6},
		{"同时间成功在前", []int64{0, 0, 0, 0, 0, 0}, []int{0}, 0, 0},
		{"部分失败被消费", []int64{0, 1, 2, 3, 4, 5, 6}, []int{2, 6}, 0, 0},
		{"成功不重用失败", []int64{0, 1, 2, 3, 4, 5, 6, 7}, []int{5, 6, 7}, 1, 6},
		{"超过阈值保留全部", []int64{0, 1, 2, 3, 4, 5, 6}, []int{6}, 1, 7},
		{"两个独立周期", []int64{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}, []int{5, 11}, 2, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := eventsAt(tc.times...)
			for _, i := range tc.success {
				events[i].Kind = "ssh.auth_success"
			}
			r, _ := runAdvanced(t, c, events)
			if len(r) != tc.hits {
				t.Fatalf("命中数量=%d，期望=%d", len(r), tc.hits)
			}
			for _, f := range r {
				if len(f.Evidence) != tc.evidence || f.StageCounts["start"] != tc.evidence-1 || f.StageCounts["finish"] != 1 || f.ReasonCode != "SEQUENCE_COMPLETED" {
					t.Fatal("阶段解释错误", f)
				}
				for i, e := range f.Evidence {
					stage := "start"
					if i == len(f.Evidence)-1 {
						stage = "finish"
					}
					if e.StageID != stage {
						t.Fatal("阶段证据错误", e)
					}
				}
			}
		})
	}
	// 第二阶段也匹配失败：同一条事件须只作为 finish，不能兼任 start。
	both := advancedRule(t, "R-003", func(m map[string]any) {
		stages := m["stages"].([]any)
		stages[1].(map[string]any)["where"] = stages[0].(map[string]any)["where"]
	})
	r, stats := runAdvanced(t, both, eventsAt(0, 1, 2, 3, 4, 5))
	if len(r) != 0 || stats.Rules["R-003"].MatchedEvents != 6 {
		t.Fatal("finish 优先或匹配统计错误")
	}
}

func TestAdvancedIsolationQuotasAndReplay(t *testing.T) {
	for _, id := range []string{"R-002", "R-003"} {
		t.Run(id, func(t *testing.T) {
			c := advancedRule(t, id, func(m map[string]any) {
				if id == "R-002" {
					m["threshold"] = 2
				} else {
					m["stages"].([]any)[0].(map[string]any)["min_count"] = 1
				}
			})
			events := eventsAt(0, 1, 2, 3)
			if id == "R-002" {
				events = httpEvents([]int64{0, 1, 2, 3}, []string{"/a", "/a", "/b", "/b"}, 404)
			} else {
				events[2].Kind = "ssh.auth_success"
				events[3].Kind = "ssh.auth_success"
			}
			events[1].SrcIP, events[3].SrcIP = "192.0.2.11", "192.0.2.11"
			want, _ := runAdvanced(t, c, events)
			if len(want) != 2 {
				t.Fatal("分组隔离错误", want)
			}
			var wg sync.WaitGroup
			for range 8 {
				wg.Go(func() {
					got, _ := runAdvanced(t, c, events)
					if !reflect.DeepEqual(got, want) {
						t.Error("并发状态或摘要不稳定")
					}
				})
			}
			wg.Wait()
			limits := engine.DefaultOptions()
			limits.MaxGroups = 1
			_, err := engine.Run(context.Background(), &iterator{events: events}, []rule.CompiledRule{c}, limits, &sink{})
			var runtimeError *engine.Error
			if !errors.As(err, &runtimeError) || runtimeError.Code != "ENGINE_RESOURCE_LIMIT" {
				t.Fatal("分组配额未生效", err)
			}
			for _, mutate := range []func(*engine.RunOptions){func(o *engine.RunOptions) { o.MaxBufferedRefs = 1 }, func(o *engine.RunOptions) { o.MaxStateBytes = 1 }, func(o *engine.RunOptions) { o.MaxEvidenceRefs = 1 }} {
				limits = engine.DefaultOptions()
				mutate(&limits)
				_, err = engine.Run(context.Background(), &iterator{events: events}, []rule.CompiledRule{c}, limits, &sink{})
				if !errors.As(err, &runtimeError) || runtimeError.Code != "ENGINE_RESOURCE_LIMIT" {
					t.Fatal("资源配额未生效", err)
				}
			}
			// 新组触及配额时回收旧组，窗口之外的状态不会永久阻塞输入。
			expired := append([]event.Event(nil), events[:2]...)
			expired[1].TimeUS = c.Config().WindowSeconds*1000000 + 1
			limits = engine.DefaultOptions()
			limits.MaxGroups = 1
			if _, err := engine.Run(context.Background(), &iterator{events: expired}, []rule.CompiledRule{c}, limits, &sink{}); err != nil {
				t.Fatal("过期状态未回收", err)
			}
		})
	}
}

func TestEightRuleGoldenVectors(t *testing.T) {
	for n := 1; n <= 8; n++ {
		id := fmt.Sprintf("R-%03d", n)
		t.Run(id, func(t *testing.T) {
			c := advancedRule(t, id, nil)
			threshold := c.Config().Threshold
			count := threshold
			if n == 3 {
				count++
			}
			times := make([]int64, count)
			paths := make([]string, count)
			for i := range times {
				times[i] = int64(i)
				paths[i] = fmt.Sprintf("/probe/%02d", i)
			}
			events := eventsAt(times...)
			if c.Config().Source == "nginx" {
				status := int64(404)
				if n == 7 {
					status = 500
				}
				if n == 8 {
					status = 403
				}
				events = httpEvents(times, paths, status)
			}
			for i := range events {
				if n == 4 {
					events[i].User.Name = fmt.Sprintf("u%d", i)
				}
				if n == 5 {
					invalid := true
					events[i].SSH = &event.SSH{InvalidUser: &invalid}
				}
				if n == 6 {
					events[i].HTTP.Path = "/.env"
				}
			}
			if n == 3 {
				events[len(events)-1].Kind = "ssh.auth_success"
			}
			r, _ := runAdvanced(t, c, events)
			if len(r) != 1 || len(r[0].Evidence) != count {
				t.Fatalf("正例或证据错误：%+v", r)
			}
			negative := append([]event.Event(nil), events[:len(events)-1]...)
			if r, _ := runAdvanced(t, c, negative); len(r) != 0 {
				t.Fatal("不足阈值不应命中")
			}
			businessNegative := append([]event.Event(nil), events...)
			for i := range businessNegative {
				e := &businessNegative[i]
				switch n {
				case 1, 3:
					e.Kind = "ssh.auth_failed"
					e.SrcIP = fmt.Sprintf("192.0.2.%d", i+1)
				case 2:
					h := *e.HTTP
					h.Path = "/same-path"
					e.HTTP = &h
				case 4:
					e.User = &event.User{Name: "same_account"}
				case 5:
					invalid := false
					e.SSH = &event.SSH{InvalidUser: &invalid}
				case 6:
					h := *e.HTTP
					h.Path = "/.env.bak"
					e.HTTP = &h
				case 7:
					h := *e.HTTP
					h.Status = 499
					e.HTTP = &h
				case 8:
					h := *e.HTTP
					h.Status = 200
					e.HTTP = &h
				}
			}
			if r, _ := runAdvanced(t, c, businessNegative); len(r) != 0 {
				t.Fatal("业务反例不应命中")
			}
			// 最早和触发事件恰在窗口两端，随后右移一微秒。
			boundary := append([]event.Event(nil), events...)
			for i := 1; i < len(boundary); i++ {
				boundary[i].TimeUS = c.Config().WindowSeconds * 1000000
			}
			if r, _ := runAdvanced(t, c, boundary); len(r) != 1 {
				t.Fatal("闭合窗口边界未命中")
			}
			if threshold > 1 {
				boundary[len(boundary)-1].TimeUS++
				if r, _ := runAdvanced(t, c, boundary); len(r) != 0 {
					t.Fatal("窗口外不应命中")
				}
			} else {
				// R-006 单条就命中，使用非列表路径作业务反例。
				boundary[0].HTTP = &event.HTTP{Method: "GET", Path: "/.env.bak", Status: 404}
				if r, _ := runAdvanced(t, c, boundary); len(r) != 0 {
					t.Fatal("敏感路径必须字面匹配")
				}
			}
		})
	}
}

func TestCountHistoricalGoldenUnchanged(t *testing.T) {
	raw, err := os.ReadFile("../testdata/rules/R-001.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
	if err != nil {
		t.Fatal(err)
	}
	events := eventsAt(1e6, 2e6, 3e6, 4e6, 5e6)
	for i := range events {
		events[i].ID = fmt.Sprint("e", i+1)
		events[i].DatasetID, events[i].SourceHost = "compat", "lab"
		events[i].RawRef = event.RawRef{FileID: "file", LineNo: int64(i + 1), RawHash: "synthetic"}
	}
	r, _ := runAdvanced(t, c, events)
	// 从 origin/main 的旧版实现独立运行取得，新增检测器不能改变历史 Count 身份。
	if c.Config().SpecHash != "6aaf4d4e6f961775b50db992919cc954cf514ddb6eccdbbce333b9d3647a9b61" || len(r) != 1 || r[0].Fingerprint != "f78ebb606689ed7fa99b2ffec2fb657e2de1af4c449a16ad5b26e9a9c160ee46" || r[0].ResultDigest != "eb60be5d97d22feff8706c243e52e4f2fdc6fc0fd7608fe8015a75257df69708" {
		t.Fatal("历史 Count 快照不兼容", r)
	}
}

func TestAdvancedAgainstFullPrefixReference(t *testing.T) {
	// 参考算法每次重扫完整历史前缀，不使用检测器的引用计数或队列实现。
	for _, id := range []string{"R-002", "R-003"} {
		c := advancedRule(t, id, func(m map[string]any) {
			m["window_seconds"] = 60
			if id == "R-002" {
				m["threshold"] = 3
			} else {
				m["stages"].([]any)[0].(map[string]any)["min_count"] = 3
			}
		})
		for seed := int64(0); seed < 12; seed++ {
			rng := rand.New(rand.NewSource(seed))
			events := make([]event.Event, 250)
			var now int64
			for i := range events {
				now += int64(rng.Intn(5)) * 10000000
				e := eventsAt(now)[0]
				e.ID = fmt.Sprint("random-", i)
				e.Index = int64(i + 1)
				e.RawRef.LineNo = int64(i + 1)
				e.SrcIP = fmt.Sprintf("192.0.2.%d", 10+rng.Intn(3))
				if id == "R-002" {
					e.Source, e.Kind, e.User = "nginx", "http.access", nil
					e.HTTP = &event.HTTP{Method: "GET", Path: fmt.Sprintf("/p%d", rng.Intn(5)), Status: 404}
				} else if rng.Intn(3) == 0 {
					e.Kind = "ssh.auth_success"
				}
				events[i] = e
			}
			got, _ := runAdvanced(t, c, events)
			want := [][]int64{}
			armed := map[string]bool{}
			lastFinish := map[string]int{}
			seenGroup := map[string]bool{}
			for i, e := range events {
				key := e.SrcIP
				if !seenGroup[key] {
					armed[key] = true
					lastFinish[key] = -1
					seenGroup[key] = true
				}
				prior := []int64{}
				values := map[string]bool{}
				for j := 0; j < i; j++ {
					p := events[j]
					if p.SrcIP != key || p.TimeUS < e.TimeUS-60e6 {
						continue
					}
					if id == "R-002" {
						values[p.HTTP.Path] = true
						prior = append(prior, p.Index)
					} else if j > lastFinish[key] && p.Kind == "ssh.auth_failed" {
						prior = append(prior, p.Index)
					}
				}
				if id == "R-002" {
					if len(values) < 3 {
						armed[key] = true
					}
					values[e.HTTP.Path] = true
					if len(values) >= 3 && armed[key] {
						want = append(want, append(prior, e.Index))
						armed[key] = false
					}
				} else if e.Kind == "ssh.auth_success" {
					if len(prior) >= 3 {
						want = append(want, append(prior, e.Index))
					}
					lastFinish[key] = i
				}
			}
			actual := [][]int64{}
			for _, f := range got {
				indices := []int64{}
				for _, e := range f.Evidence {
					indices = append(indices, e.EventIndex)
				}
				actual = append(actual, indices)
			}
			if !reflect.DeepEqual(actual, want) {
				t.Fatalf("%s seed=%d 与完整前缀参考不一致\n实际=%v\n期望=%v", id, seed, actual, want)
			}
		}
	}
}

// 三组轮换时，配额恰好只够保留窗口内的引用。过期、消费和同名组重建
// 不应改变命中、证据、指纹，窗口外的引用也不应占用下一个周期的配额。
func TestRotatingGroupsAtReferenceLimit(t *testing.T) {
	for _, id := range []string{"R-001", "R-002", "R-003"} {
		t.Run(id, func(t *testing.T) {
			compiled := advancedRule(t, id, func(m map[string]any) {
				m["window_seconds"] = 6
				if id == "R-003" {
					m["stages"].([]any)[0].(map[string]any)["min_count"] = 2
				} else {
					m["threshold"] = 3
				}
			})
			input := eventsAt(make([]int64, 360)...)
			for i := range input {
				e := &input[i]
				e.TimeUS = int64(i) * 1_000_000
				e.SourceHost = fmt.Sprintf("host-%d", i%3)
				if i%12 >= 9 {
					e.SourceHost += "-isolated"
				}
				switch id {
				case "R-002":
					e.Source, e.Kind, e.User = "nginx", "http.access", nil
					e.HTTP = &event.HTTP{Method: "GET", Path: fmt.Sprintf("/%d", i/3%5), Status: 404}
				case "R-003":
					if i%24 >= 6 && i%24 < 9 {
						e.Kind = "ssh.auth_success"
					}
				}
			}
			want, _ := runAdvanced(t, compiled, input)
			if len(want) == 0 {
				t.Fatal("测试应包含重复阈值周期")
			}
			output := &sink{}
			options := engine.DefaultOptions()
			options.MaxBufferedRefs = 7
			stats, err := engine.Run(t.Context(), &iterator{events: input}, []rule.CompiledRule{compiled}, options, output)
			if err != nil || stats.PeakBufferedRefs != 7 || !reflect.DeepEqual(want, output.results) {
				t.Fatalf("逐步清理后的结果与宽松配额不同，命中 %d/%d，统计 %+v，错误 %v", len(output.results), len(want), stats, err)
			}
		})
	}
}
