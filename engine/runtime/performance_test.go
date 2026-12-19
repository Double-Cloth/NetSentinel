package runtime_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"math/rand"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	engine "github.com/Double-Cloth/NetSentinel/engine/runtime"
)

const (
	performanceSeed              = 20261125
	performanceInputDigest100000 = "2c98b6c843a7163eb65449194b4c5ac28a75bd5247b1ac15cf00f4253b760043"
	performanceResultDigest      = "a7582434326bb4c529235bfeb7da82746b454d41e307ea3b12f88f713e89479e"
)

var performanceTriggers = map[string][]int64{
	"R-001": {109},
	"R-002": {140},
	"R-003": {111},
	"R-004": {209, 309},
	"R-005": {319},
	"R-006": {202},
	"R-007": {340},
	"R-008": {420},
}

var performanceMatches = map[string]int{
	"R-001": 20,
	"R-002": 20,
	"R-004": 20,
	"R-005": 10,
	"R-006": 1,
	"R-007": 20,
	"R-008": 10,
}

var performanceEvidence = map[string]int{
	"R-001": 5,
	"R-002": 20,
	"R-003": 6,
	"R-004": 5,
	"R-005": 10,
	"R-006": 1,
	"R-007": 20,
	"R-008": 10,
}

func performanceRules(t testing.TB) []rule.CompiledRule {
	t.Helper()
	rules := make([]rule.CompiledRule, 0, 8)
	for n := 1; n <= 8; n++ {
		raw, err := os.ReadFile(fmt.Sprintf("../testdata/rules/R-%03d.json", n))
		if err != nil {
			t.Fatal(err)
		}
		candidate, err := rule.Compile(rule.Snapshot{Spec: raw, SemanticsVersion: rule.SemanticsVersion})
		if err != nil {
			t.Fatal(err)
		}
		published, err := rule.Compile(rule.Snapshot{Spec: raw, Version: 1, SpecHash: candidate.Config().SpecHash, SemanticsVersion: rule.SemanticsVersion})
		if err != nil {
			t.Fatal(err)
		}
		rules = append(rules, published)
	}
	return rules
}

// performanceEvents 在计时前构造有序的合成输入；偶数位 SSH、奇数位 Nginx。
func performanceEvents(count int) []event.Event {
	if count < 1000 || count%2 != 0 {
		panic("性能夹具要求至少 1000 条且为偶数")
	}
	rng := rand.New(rand.NewSource(performanceSeed))
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()
	events := make([]event.Event, count)
	for i := range events {
		line := int64(i + 1)
		e := event.Event{
			SchemaVersion: 1,
			ID:            fmt.Sprintf("perf-event-%06d", line),
			Index:         line,
			DatasetID:     "performance-mixed-v1",
			TimeUS:        base + int64(i)*1_000_000,
			SrcIP:         fmt.Sprintf("198.51.100.%d", rng.Intn(200)+1),
			RawRef:        event.RawRef{FileID: "performance-synthetic-v1", LineNo: line, RawHash: fmt.Sprintf("synthetic-%06d", line)},
		}
		if i%2 == 0 {
			e.Source, e.SourceHost, e.Kind = "ssh", fmt.Sprintf("ssh-node-%d", rng.Intn(4)), "ssh.auth_success"
			e.User = &event.User{Name: fmt.Sprintf("user-%d", rng.Intn(8))}
			switch {
			case i >= 100 && i <= 110:
				e.SourceHost, e.SrcIP, e.User.Name = "ssh-target", "192.0.2.201", "root"
				if i != 110 {
					e.Kind = "ssh.auth_failed"
				}
			case i >= 200 && i <= 208:
				e.SourceHost, e.SrcIP, e.Kind = "ssh-target", "192.0.2.202", "ssh.auth_failed"
				e.User.Name = fmt.Sprintf("account-%d", (i-200)/2)
			case i >= 300 && i <= 318:
				e.SourceHost, e.SrcIP, e.Kind = "ssh-target", "192.0.2.203", "ssh.auth_failed"
				e.User.Name = fmt.Sprintf("invalid-%d", (i-300)/2)
				invalid := true
				e.SSH = &event.SSH{InvalidUser: &invalid}
			}
		} else {
			e.Source, e.SourceHost, e.Kind = "nginx", fmt.Sprintf("web-node-%d", rng.Intn(4)), "http.access"
			e.HTTP = &event.HTTP{Method: "GET", Path: fmt.Sprintf("/ordinary/%d", rng.Intn(32)), Status: 200}
			switch {
			case i >= 101 && i <= 139:
				e.SourceHost, e.SrcIP, e.HTTP.Status = "web-target", "192.0.2.211", 404
				e.HTTP.Path = fmt.Sprintf("/missing/%d", (i-101)/2)
			case i == 201:
				e.SourceHost, e.SrcIP, e.HTTP.Path = "web-target", "192.0.2.212", "/.env"
			case i >= 301 && i <= 339:
				e.SourceHost, e.HTTP.Status = "web-errors", 503
			case i >= 401 && i <= 419:
				e.SourceHost, e.SrcIP, e.HTTP.Status = "web-target", "192.0.2.213", 403
				e.HTTP.Path = fmt.Sprintf("/denied/%d", (i-401)/2)
			}
		}
		events[i] = e
	}
	return events
}

func performanceDigest(h hash.Hash, value any) string {
	if err := json.NewEncoder(h).Encode(value); err != nil {
		panic(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func checkPerformanceResult(t testing.TB, count int, stats engine.RunStats, results []finding.Finding) string {
	t.Helper()
	if stats.InputEvents != count || stats.Findings != 9 || len(results) != 9 || stats.EvidenceRefs != 82 {
		t.Fatalf("输入、命中或证据数与金标准不符：input=%d, findings=%d, evidence=%d, output=%d", stats.InputEvents, stats.Findings, stats.EvidenceRefs, len(results))
	}
	actual := make(map[string][]int64, 8)
	digests := make([]string, 0, len(results))
	for _, f := range results {
		actual[f.RuleID] = append(actual[f.RuleID], f.TriggerIndex)
		if f.Fingerprint == "" || f.ResultDigest == "" || f.TriggerEventID == "" || len(f.Evidence) != performanceEvidence[f.RuleID] {
			t.Fatalf("规则 %s 的身份或证据数错误：%+v", f.RuleID, f)
		}
		for _, ref := range f.Evidence {
			if ref.EventIndex > f.TriggerIndex || ref.RawRef.LineNo != ref.EventIndex {
				t.Fatalf("规则 %s 的证据顺序或原文引用错误", f.RuleID)
			}
		}
		digests = append(digests, f.ResultDigest)
	}
	if !reflect.DeepEqual(actual, performanceTriggers) {
		t.Fatalf("触发点与金标准不符：got=%v, want=%v", actual, performanceTriggers)
	}
	for id, triggers := range performanceTriggers {
		matched := performanceMatches[id]
		if id == "R-003" {
			matched = count / 2
		}
		if stats.Rules[id] == nil || stats.Rules[id].Findings != len(triggers) || stats.Rules[id].EvaluatedEvents != count/2 || stats.Rules[id].MatchedEvents != matched || stats.Rules[id].SkippedMissingGroup != 0 || stats.Rules[id].SkippedMissingDistinct != 0 {
			t.Fatalf("规则 %s 的统计与金标准不符：%+v", id, stats.Rules[id])
		}
	}
	return performanceDigest(sha256.New(), digests)
}

func TestPerformanceFixtureGolden(t *testing.T) {
	input := performanceEvents(1000)
	rules := performanceRules(t)
	first := &sink{}
	stats, err := engine.Run(context.Background(), &iterator{events: input}, rules, engine.DefaultOptions(), first)
	if err != nil {
		t.Fatal(err)
	}
	wantDigest := checkPerformanceResult(t, len(input), stats, first.results)
	if wantDigest != performanceResultDigest {
		t.Fatalf("金标准结果摘要变化：got=%s, want=%s", wantDigest, performanceResultDigest)
	}
	second := &sink{}
	stats, err = engine.Run(context.Background(), &iterator{events: input}, rules, engine.DefaultOptions(), second)
	if err != nil || checkPerformanceResult(t, len(input), stats, second.results) != wantDigest {
		t.Fatalf("相同快照的结果不稳定：%v", err)
	}
	t.Logf("夹具 seed=%d，输入摘要=%s，结果摘要=%s", performanceSeed, performanceDigest(sha256.New(), input), wantDigest)
}

func BenchmarkEightRules100000(b *testing.B) {
	input := performanceEvents(100000)
	rules := performanceRules(b)
	inputDigest := performanceDigest(sha256.New(), input)
	if inputDigest != performanceInputDigest100000 {
		b.Fatalf("输入摘要变化：got=%s, want=%s", inputDigest, performanceInputDigest100000)
	}
	ruleHashes := make([]string, len(rules))
	for i, compiled := range rules {
		ruleHashes[i] = compiled.Config().SpecHash
	}
	b.Logf("夹具 seed=%d，输入摘要=%s，规则摘要=%s，语义版本=%s", performanceSeed, inputDigest, performanceDigest(sha256.New(), ruleHashes), rule.SemanticsVersion)
	b.ReportAllocs()
	var firstDigest string
	for b.Loop() {
		output := &sink{}
		stats, err := engine.Run(b.Context(), &iterator{events: input}, rules, engine.DefaultOptions(), output)
		if err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		digest := checkPerformanceResult(b, len(input), stats, output.results)
		if digest != performanceResultDigest {
			b.Fatalf("金标准结果摘要变化：got=%s, want=%s", digest, performanceResultDigest)
		}
		if firstDigest == "" {
			firstDigest = digest
		} else if digest != firstDigest {
			b.Fatalf("重复运行结果不稳定：got=%s, want=%s", digest, firstDigest)
		}
		b.StartTimer()
	}
	b.Logf("结果摘要=%s", firstDigest)
}

// 固定窗口与配额，分别压测逐个过期的高基数分组、大窗口及密集输出。
func BenchmarkWindowPressure(b *testing.B) {
	rules := performanceRules(b)
	b.Run("RotatingGroups", func(b *testing.B) {
		input := eventsAt(make([]int64, 10000)...)
		for i := range input {
			input[i].TimeUS = int64(i) * 300_000
			input[i].User.Name = fmt.Sprintf("u%d", i)
		}
		options := engine.DefaultOptions()
		options.MaxGroups = 1001 // 300 秒闭区间，每 300 毫秒一个新分组。
		b.ReportAllocs()
		for b.Loop() {
			stats, err := engine.Run(b.Context(), &iterator{events: input}, rules[:1], options, &sink{})
			if err != nil || stats.InputEvents != len(input) || stats.Findings != 0 ||
				stats.PeakGroups != options.MaxGroups || stats.PeakBufferedRefs != options.MaxGroups {
				b.Fatal(stats, err)
			}
		}
	})
	b.Run("LargeWindow", func(b *testing.B) {
		const count = 5000
		compiled := advancedRule(b, "R-002", func(m map[string]any) {
			m["window_seconds"], m["threshold"] = 86400, count
		})
		times, paths := make([]int64, count), make([]string, count)
		for i := range times {
			times[i] = int64(i) * 86_400_000_000 / (count - 1)
			paths[i] = fmt.Sprintf("/resource/%d", i)
		}
		input := httpEvents(times, paths, 404)
		b.ReportAllocs()
		for b.Loop() {
			output := &sink{}
			stats, err := engine.Run(b.Context(), &iterator{events: input}, []rule.CompiledRule{compiled}, engine.DefaultOptions(), output)
			if err != nil || stats.InputEvents != count || stats.Findings != 1 || stats.EvidenceRefs != count ||
				output.results[0].ActualDistinct != count || output.results[0].WindowStartUS != 0 {
				b.Fatal(stats, err)
			}
			if got := output.results[0].ResultDigest; got != "7d942ca2c3e9cc6fd864c13c008e9ec90d4920156cf29f0d2bfda6d162a85da3" {
				b.Fatalf("大窗口与 f086977 结果摘要不一致 %s", got)
			}
		}
	})
	b.Run("DenseFindings", func(b *testing.B) {
		input := performanceEvents(2000)
		for i := range input {
			if input[i].Source == "nginx" {
				input[i].SourceHost = fmt.Sprintf("web-%d", i)
				input[i].HTTP.Path = "/.env"
			}
		}
		b.ReportAllocs()
		for b.Loop() {
			output := &sink{}
			stats, err := engine.Run(b.Context(), &iterator{events: input}, rules[5:6], engine.DefaultOptions(), output)
			if err != nil || stats.InputEvents != len(input) || stats.Findings != 1000 || stats.EvidenceRefs != 1000 {
				b.Fatal(stats, err)
			}
			b.StopTimer()
			digests := make([]string, len(output.results))
			for i, f := range output.results {
				if f.TriggerIndex != int64(2*i+2) || len(f.Evidence) != 1 || f.Evidence[0].EventID != input[2*i+1].ID {
					b.Fatal("密集输出的触发顺序或证据发生变化")
				}
				digests[i] = f.ResultDigest
			}
			if got := performanceDigest(sha256.New(), digests); got != "3dfc68b2cd8523887e6a8f1154fa237f4b7631709e5895f8f3da38aec9e6c394" {
				b.Fatalf("密集输出与 f086977 结果摘要不一致 %s", got)
			}
			b.StartTimer()
		}
	})
}
