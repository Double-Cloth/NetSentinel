// Package runtime 通过迭代器和接收器执行确定性的离线分析。
package runtime

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/Double-Cloth/NetSentinel/engine/detector"
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

type EventIterator interface {
	Next(context.Context) (event.Event, bool, error)
}
type FindingSink interface {
	Write(context.Context, finding.Finding) error
}

// MaxRulesPerRun 是一次运行可接受的规则数上限。
const MaxRulesPerRun = 100

type RunOptions struct {
	MaxEvents, MaxGroups, MaxBufferedRefs, MaxStateBytes, MaxFindings, MaxEvidenceRefs int
}

func DefaultOptions() RunOptions {
	return RunOptions{MaxEvents: 1000000, MaxGroups: 20000, MaxBufferedRefs: 200000, MaxStateBytes: 64 * 1024 * 1024, MaxFindings: 50000, MaxEvidenceRefs: 1000000}
}

type RuleStats struct {
	EvaluatedEvents        int `json:"evaluated_events"`
	MatchedEvents          int `json:"matched_events"`
	SkippedMissingGroup    int `json:"skipped_missing_group"`
	SkippedMissingDistinct int `json:"skipped_missing_distinct,omitempty"`
	Findings               int `json:"findings"`
}

type RunStats struct {
	InputEvents      int                   `json:"input_events"`
	Findings         int                   `json:"findings"`
	EvidenceRefs     int                   `json:"evidence_refs"`
	PeakGroups       int                   `json:"peak_groups"`
	PeakBufferedRefs int                   `json:"peak_buffered_refs"`
	Elapsed          time.Duration         `json:"engine_elapsed_ns"`
	Rules            map[string]*RuleStats `json:"rules"`
}

type Error struct {
	Code  string
	Phase string
	Cause error
}

func (e *Error) Error() string { return e.Code + " " + e.Phase + ": " + e.Cause.Error() }
func (e *Error) Unwrap() error { return e.Cause }

type execution struct {
	compiled rule.CompiledRule
	config   rule.Config
	detector statefulDetector
	stats    *RuleStats
}

type statefulDetector interface {
	Push(context.Context, event.Event, string, []any) (*finding.Finding, error)
	State() (int, int, int)
	Prune(int64)
}

// Run 的接收器可以先暂存结果，调用方在成功后统一发布。
func Run(ctx context.Context, input EventIterator, rules []rule.CompiledRule, options RunOptions, sink FindingSink) (stats RunStats, err error) {
	start := time.Now()
	defer func() { stats.Elapsed = time.Since(start) }()
	stats.Rules = map[string]*RuleStats{}
	fail := func(code, phase string, cause error) error {
		if canceled := ctx.Err(); canceled != nil && errors.Is(cause, canceled) {
			code = "ENGINE_CANCELED"
		}
		return &Error{Code: code, Phase: phase, Cause: cause}
	}
	if input == nil || sink == nil || len(rules) == 0 || len(rules) > MaxRulesPerRun {
		return stats, fail("ENGINE_CONFIG_INVALID", "initializing", fmt.Errorf("输入、输出或规则数量无效"))
	}
	for _, limit := range []int{options.MaxEvents, options.MaxGroups, options.MaxBufferedRefs, options.MaxStateBytes, options.MaxFindings, options.MaxEvidenceRefs} {
		if limit <= 0 {
			return stats, fail("ENGINE_CONFIG_INVALID", "initializing", fmt.Errorf("配额必须为正整数"))
		}
	}
	executions, err := prepare(rules, stats.Rules)
	if err != nil {
		return stats, fail("ENGINE_CONFIG_INVALID", "initializing", err)
	}
	var usage windowUsage
	seen := map[string]bool{}
	seenBytes := 0
	var previous event.Event
	for {
		if err := ctx.Err(); err != nil {
			return stats, fail("ENGINE_CANCELED", "reading", err)
		}
		e, exists, err := input.Next(ctx)
		if err != nil {
			return stats, fail("ENGINE_INPUT_FAILED", "reading", err)
		}
		if err := ctx.Err(); err != nil {
			return stats, fail("ENGINE_CANCELED", "reading", err)
		}
		if !exists {
			return stats, nil
		}
		if err := e.Validate(); err != nil {
			return stats, fail("INPUT_EVENT_INVALID", "reading", err)
		}
		if seen[e.ID] || (stats.InputEvents > 0 && (e.DatasetID != previous.DatasetID || e.Index <= previous.Index || e.TimeUS < previous.TimeUS)) {
			return stats, fail("INPUT_ORDER_INVALID", "reading", fmt.Errorf("事件身份重复或输入顺序无效"))
		}
		if stats.InputEvents >= options.MaxEvents {
			return stats, fail("ENGINE_RESOURCE_LIMIT", "reading", fmt.Errorf("输入事件数超限"))
		}
		seen[e.ID] = true
		seenBytes += len(e.ID)
		previous = e
		stats.InputEvents++
		for i := range executions {
			run := &executions[i]
			if run.config.Source != e.Source {
				continue
			}
			run.stats.EvaluatedEvents++
			result, changed, err := run.detect(ctx, e, &usage)
			if err != nil {
				return stats, fail("ENGINE_DETECTION_FAILED", "detecting", err)
			}
			if !changed {
				continue
			}
			if err := usage.check(executions, options, e.TimeUS, seenBytes, &stats); err != nil {
				return stats, err
			}
			if result == nil {
				continue
			}
			if stats.Findings >= options.MaxFindings || stats.EvidenceRefs+len(result.Evidence) > options.MaxEvidenceRefs {
				return stats, fail("ENGINE_RESOURCE_LIMIT", "detecting", fmt.Errorf("输出结果或证据数量超限"))
			}
			if err := ctx.Err(); err != nil {
				return stats, fail("ENGINE_CANCELED", "writing", err)
			}
			if err := sink.Write(ctx, *result); err != nil {
				return stats, fail("ENGINE_SINK_FAILED", "writing", err)
			}
			stats.Findings++
			stats.EvidenceRefs += len(result.Evidence)
			run.stats.Findings++
		}
		if err := usage.check(executions, options, e.TimeUS, seenBytes, &stats); err != nil {
			return stats, err
		}
	}
}

func prepare(rules []rule.CompiledRule, stats map[string]*RuleStats) ([]execution, error) {
	runs := make([]execution, 0, len(rules))
	for _, compiled := range rules {
		config := compiled.Config()
		if stats[config.RuleID] != nil {
			return nil, fmt.Errorf("规则 ID 重复")
		}
		var state statefulDetector
		switch config.Type {
		case "count":
			state = detector.NewCount(config)
		case "distinct":
			state = detector.NewDistinct(config)
		case "sequence":
			state = detector.NewSequence(compiled)
		default:
			return nil, fmt.Errorf("规则无效")
		}
		stats[config.RuleID] = &RuleStats{}
		runs = append(runs, execution{compiled: compiled, config: config, detector: state, stats: stats[config.RuleID]})
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].config.RuleID < runs[j].config.RuleID })
	return runs, nil
}

// 只在可能改变窗口时构造规范分组键。无起点的 finish 仍计入匹配统计。
func (run *execution) detect(ctx context.Context, e event.Event, usage *windowUsage) (*finding.Finding, bool, error) {
	finish := run.compiled.MatchFinish(e)
	if !finish && !run.compiled.Match(e) {
		return nil, false, nil
	}
	run.stats.MatchedEvents++
	groups, refs, size := run.detector.State()
	if finish && groups == 0 {
		return nil, false, nil
	}
	values := make([]any, 0, len(run.config.GroupBy))
	for _, field := range run.config.GroupBy {
		value, ok := e.Field(field)
		if !ok || value == "" {
			run.stats.SkippedMissingGroup++
			return nil, false, nil
		}
		values = append(values, value)
	}
	if run.config.Type == "distinct" {
		if value, ok := e.Field(run.config.DistinctField); !ok || value == "" {
			run.stats.SkippedMissingDistinct++
			return nil, false, nil
		}
	}
	key, err := rule.CanonicalJSON(values)
	if err != nil {
		return nil, false, err
	}
	result, err := run.detector.Push(ctx, e, string(key), values)
	g, r, b := run.detector.State()
	usage.groups += g - groups
	usage.refs += r - refs
	usage.bytes += b - size
	return result, true, err
}

// 每次 Push 只更新当前规则的增量，触及上限才回收并重新汇总全部窗口。
type windowUsage struct{ groups, refs, bytes int }

func (u windowUsage) exceeds(o RunOptions, seenBytes int) bool {
	return u.groups > o.MaxGroups || u.refs > o.MaxBufferedRefs || u.bytes+seenBytes > o.MaxStateBytes
}

func (u *windowUsage) check(runs []execution, options RunOptions, now int64, seenBytes int, stats *RunStats) error {
	if u.exceeds(options, seenBytes) {
		*u = windowUsage{}
		for i := range runs {
			state := runs[i].detector
			state.Prune(now)
			g, r, b := state.State()
			u.groups += g
			u.refs += r
			u.bytes += b
		}
		if u.exceeds(options, seenBytes) {
			return &Error{Code: "ENGINE_RESOURCE_LIMIT", Phase: "detecting", Cause: fmt.Errorf("窗口状态超限")}
		}
	}
	stats.PeakGroups = max(stats.PeakGroups, u.groups)
	stats.PeakBufferedRefs = max(stats.PeakBufferedRefs, u.refs)
	return nil
}
