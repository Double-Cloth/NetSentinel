package agent

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

type Step struct {
	Tool    string `json:"tool"`
	Purpose string `json:"purpose"`
	Summary string `json:"summary"`
	Count   int    `json:"count"`
	Elapsed int64  `json:"elapsed_ms"`
}
type Record struct {
	Steps  []Step           `json:"steps"`
	Facts  map[string]*Fact `json:"facts"`
	Report *Report          `json:"report,omitempty"`
}

const maxRequests = 8
const maxTools = 12
const reportRounds = 2

func encoded(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func (s *Service) investigate(ctx context.Context, run Run, out *Record) (string, string) {
	m := newMemory(s.analysis, run.AlertID)
	out.Facts = m.facts
	goal := map[string]string{"explain": "解释本次命中", "related": "核查关联行为，重点核查失败后的同组成功登录"}[run.Goal]
	msgs := []message{{Role: "system", Content: prompt}, {Role: "user", Content: encoded(object{
		"goal": goal, "alert": m.root, "requests": maxRequests, "queries": min(maxTools, maxRequests-reportRounds),
	})}}
	tools := investigationSchemas(run.Goal)
	repeats := map[string]int{}
	ids := map[string]bool{}
	queries := 0
	for round := 1; round <= maxRequests; round++ {
		if !s.authorized(ctx, run) {
			return "failed", "权限已撤销或调查已停止"
		}
		start := time.Now()
		one, cancel := context.WithTimeout(ctx, 25*time.Second)
		c, err := s.model.next(one, msgs, tools)
		cancel()
		if !s.authorized(ctx, run) {
			return "failed", "权限已撤销或调查已停止"
		}
		if err != nil {
			switch {
			case errors.Is(err, context.DeadlineExceeded):
				return "failed", "模型请求超时"
			case errors.Is(err, errBudget):
				return m.partialReport(run.Goal, out, "调查上下文已达长度上限")
			case errors.Is(err, ErrChat):
				return "failed", err.Error()
			default:
				return "failed", errModel.Error()
			}
		}
		if ids[c.ID] {
			return "failed", errProtocol.Error()
		}
		ids[c.ID] = true
		fn := c.Function
		a, ok := parse(fn)
		step := Step{Tool: "invalid", Purpose: "修正查询"}
		var data object
		problem := ""
		offered := slices.ContainsFunc(tools, func(tool object) bool {
			return tool["function"].(object)["name"] == fn.Name
		})
		if !offered && len(tools) == 1 {
			problem = "查询已结束，请用 finish_investigation 提交报告，缺证时选择 inconclusive"
		} else if !ok || !offered {
			problem = "未知工具或参数不符合 Schema，检查字段、类型及范围"
		} else {
			step.Tool, step.Purpose = fn.Name, a.Purpose
			if fn.Name == "finish_investigation" {
				out.Report, problem = m.verify(run.Goal, a)
			} else {
				keyArgs := a
				keyArgs.Purpose = ""
				key := fn.Name + encoded(keyArgs)
				repeats[key]++
				switch repeats[key] {
				case 1:
					queries++
					read, stop := context.WithTimeout(ctx, 4*time.Second)
					data, step.Count, err = m.query(read, fn.Name, a)
					stop()
					if err != nil {
						problem = err.Error()
					}
				case 2:
					problem = "相同查询没有新信息，请换条件或结束"
				default:
					return "failed", "持续重复相同查询"
				}
			}
		}
		if problem != "" {
			step.Summary = problem
			c.Function.Arguments = "{}"
		} else if out.Report != nil {
			step.Summary = "报告已核验"
		} else {
			if fn.Name == "list_evidence" {
				step.Summary = "已核对命中快照与原始行引用"
				if step.Count == 0 {
					step.Summary = "该页没有命中证据"
				}
				if more, _ := data["has_more"].(bool); more {
					step.Summary += "，仍有下一页"
				}
			} else if ref, ok := data["ref"].(string); ok && m.facts[ref] != nil {
				step.Summary = m.facts[ref].Text
			}
		}
		step.Elapsed = time.Since(start).Milliseconds()
		out.Steps = append(out.Steps, step)
		if errors.Is(err, errRead) {
			return "failed", errRead.Error()
		}
		if out.Report != nil {
			if a.Decision == "inconclusive" || a.Decision == "no_success_in_scope" {
				return "inconclusive", "证据不足"
			}
			return "succeeded", "报告已核验"
		}
		if round == maxRequests {
			break
		}
		if err := s.progress(ctx, run.ID, out); err != nil {
			return "failed", "步骤保存失败"
		}
		refs := []string{m.root}
		for k := range m.facts {
			if k != m.root {
				refs = append(refs, k)
			}
		}
		for k := range m.allowed {
			if !slices.Contains(refs, k) {
				refs = append(refs, k)
			}
		}
		slices.Sort(refs)
		gaps := m.gaps(run.Goal)
		reportRefs, ready := m.reportRefs(run.Goal)
		// 单轮只执行一个调用。无论还缺哪些事实，都为报告和一次纠错留出请求。
		remaining := max(0, min(maxTools-queries, maxRequests-round-reportRounds))
		if remaining == 0 || (ready && len(gaps) == 0) {
			remaining = 0
			tools = []object{finishSchema}
		}
		observation := object{
			"data": data, "error": problem, "available": refs, "report_refs": reportRefs, "gaps": gaps,
			"remaining_requests": maxRequests - round, "remaining_queries": remaining, "remaining_seconds": int(time.Until(run.deadline).Seconds()),
		}
		msgs = append(msgs, message{Role: "assistant", Calls: []call{c}}, message{Role: "tool", CallID: c.ID, Content: encoded(observation)})
	}
	return m.partialReport(run.Goal, out, "调查已达请求次数上限")
}
