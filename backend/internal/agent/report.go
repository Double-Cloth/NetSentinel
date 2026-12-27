package agent

import (
	"cmp"
	"maps"
	"slices"
	"strings"
)

type Report struct {
	Partial     bool     `json:"partial,omitempty"`
	Decision    string   `json:"decision"`
	Summary     string   `json:"summary"`
	Impact      string   `json:"impact,omitempty"`
	Refs        []string `json:"refs"`
	Timeline    []string `json:"timeline"`
	Hypothesis  string   `json:"hypothesis"`
	Alternative string   `json:"alternative"`
	Missing     string   `json:"missing"`
	Check       string   `json:"check"`
	Draft       string   `json:"draft"`
}

func (m *memory) gaps(goal string) []string {
	gaps := []string{}
	if m.facts[m.root] == nil {
		gaps = append(gaps, "尚未读取告警详情")
	}
	evidence, rule, context := false, false, false
	for ref, f := range m.facts {
		evidence = evidence || slices.Contains(f.Origins, m.root)
		rule = rule || (strings.HasPrefix(ref, "R") && f.AlertID == m.anchor.ID)
		context = context || f.Scope != nil
	}
	if !rule {
		gaps = append(gaps, "未核对历史规则")
	}
	if !evidence {
		gaps = append(gaps, "尚未核对触发告警的事件")
	}
	if goal == "related" && !context {
		gaps = append(gaps, "尚未查询同一来源的前后活动")
	}
	return gaps
}

func (c *coverage) emptySuccess() bool {
	return c != nil && c.Mode == "later_success" && c.Offset == 0 && !c.More && len(c.Results) == 0
}

// 成功本身可能就是序列的完成事件，此时此前的失败也属于原告警。
func (m *memory) sequenceFailure(ref string) bool {
	e := m.events[ref]
	return m.trigger.Kind == "ssh.auth_success" && e.Kind == "ssh.auth_failed" && sameEntity(e, m.trigger) &&
		m.facts[ref].Stages[m.root] == "start" && e.TimeUS <= m.trigger.TimeUS
}

// 只从已读事实选择候选结论，提交时仍由 verify 独立核验。空字符串表示需要继续查证。
func (m *memory) reportRefs(goal string) ([]string, string) {
	refs := []string{}
	var evidence, related, success, empty, start string
	rule := false
	for _, ref := range slices.Sorted(maps.Keys(m.facts)) {
		f := m.facts[ref]
		if ref == m.root || (f.RuleHash != "" && f.AlertID == m.anchor.ID) {
			refs = append(refs, ref)
			rule = rule || f.RuleHash != ""
		}
		if f.Scope.emptySuccess() {
			empty = ref
		}
		e, ok := m.events[ref]
		if !ok || goal == "related" && !sameEntity(e, m.trigger) {
			continue
		}
		if slices.Contains(f.Origins, m.root) {
			if evidence == "" || e.ID == m.trigger.ID {
				evidence = ref
			}
			if m.sequenceFailure(ref) {
				start = ref
			}
		} else if goal == "related" && e.TimeUS != m.trigger.TimeUS {
			if related == "" || (e.TimeUS > m.trigger.TimeUS && m.events[related].TimeUS < m.trigger.TimeUS) {
				related = ref
			}
			if e.Kind == "ssh.auth_success" && e.TimeUS > m.trigger.TimeUS && (success == "" || e.TimeUS < m.events[success].TimeUS) {
				success = ref
			}
		}
	}
	if evidence == "" {
		return refs, ""
	}
	refs = append(refs, evidence)
	if goal == "explain" {
		if rule && m.facts[m.root] != nil {
			return refs, "explained"
		}
		return refs, ""
	}
	if m.trigger.Kind == "ssh.auth_failed" {
		if success != "" {
			return append(refs, success), "later_success"
		}
		if empty != "" {
			return append(refs, empty), "no_success_in_scope"
		}
		return refs, ""
	}
	if start != "" && m.facts[evidence].Stages[m.root] == "finish" && m.events[evidence].ID == m.trigger.ID {
		refs = append(refs, start)
		if related != "" {
			refs = append(refs, related)
		}
		return refs, "related"
	}
	if related != "" {
		return append(refs, related), "related"
	}
	return refs, ""
}

// 模型可能因为无法判断操作人是否获授权而放弃报告。先检查原引用，再独立校验可证实的事件。
func (m *memory) finish(goal string, a arguments, canQuery bool) (*Report, string) {
	r, problem := m.verify(goal, a)
	if r == nil || a.Decision != "inconclusive" {
		return r, problem
	}
	refs, decision := m.reportRefs(goal)
	if decision != "" {
		a.Decision, a.Refs = decision, refs
		return m.verify(goal, a)
	}
	if canQuery {
		if goal == "related" {
			if !slices.ContainsFunc(refs, func(ref string) bool { return m.events[ref].ID != "" }) {
				return nil, "请用 list_evidence 核对触发事件所在页的命中证据"
			}
			if m.trigger.Kind == "ssh.auth_failed" {
				return nil, "请用 search_context_events 的 later_success 首页核对后续成功登录"
			}
		}
		if gaps := m.gaps(goal); len(gaps) > 0 {
			return nil, strings.Join(gaps, "、") + "，请先补查"
		}
	}
	return r, ""
}

// 本地上限不抹去已查事实，也不把未通过核验的模型判断写成成功结论。
func (m *memory) partialReport(goal string, out *Record, reason string) (string, string) {
	refs, _ := m.reportRefs(goal)
	report, _ := m.verify(goal, arguments{Decision: "inconclusive", Refs: refs})
	if report == nil {
		return "failed", reason + "，未获得可核验的记录，请检查模型的工具调用配置"
	}
	report.Partial = true
	report.Missing = reason + "，本次调查未完成。" + report.Missing
	report.Draft = report.Summary + report.Missing + report.Check
	out.Report = report
	return "inconclusive", reason
}

func (m *memory) verify(goal string, a arguments) (*Report, string) {
	if len(m.facts) == 0 {
		return nil, "尚无真实查询，请先查证"
	}
	r := &Report{Decision: a.Decision, Refs: a.Refs, Hypothesis: a.Hypothesis, Check: a.Check}
	r.Timeline = []string{}
	anchor, rule, evidence, start, finish := false, false, false, false, false
	var related string
	var empty *coverage
	seen := map[string]bool{}
	for _, ref := range a.Refs {
		f := m.facts[ref]
		if f == nil || seen[ref] {
			return nil, "存在未读取、重复或无效的引用，请只使用本次观察中的事实引用"
		}
		seen[ref] = true
		anchor = anchor || ref == m.root
		rule = rule || strings.HasPrefix(ref, "R") && f.AlertID == m.anchor.ID
		if f.Scope.emptySuccess() {
			empty = f.Scope
		}
		if goal == "explain" && (f.Scope != nil || f.AlertID != "" && f.AlertID != m.anchor.ID) {
			return nil, "解释仅引用当前告警和命中时的规则、证据"
		}
		if e, ok := m.events[ref]; ok {
			if slices.Contains(f.Origins, m.root) {
				evidence = true
				start = start || m.sequenceFailure(ref)
				finish = finish || e.ID == m.trigger.ID && f.Stages[m.root] == "finish"
			} else if sameEntity(e, m.trigger) && e.TimeUS != m.trigger.TimeUS {
				related = ref
			}
		}
	}
	if a.Decision != "inconclusive" && !evidence {
		return nil, "缺少锚点的真实命中事件引用"
	}
	if a.Decision == "explained" {
		if goal != "explain" || !anchor || !rule {
			return nil, "解释须对应解释目标，引用锚点、历史规则和命中事件"
		}
	} else if a.Decision != "inconclusive" && goal != "related" {
		return nil, "请按解释目标提交"
	}
	// 关联计数仅包含与触发事件严格同组的已读事件。把共享事件折叠为一个时间点。
	var first *Fact
	for ref, e := range m.events {
		f := m.facts[ref]
		if goal == "related" && !sameEntity(e, m.trigger) {
			if seen[ref] {
				return nil, "事件与触发实体不符"
			}
			continue
		}
		if goal == "explain" && !slices.Contains(f.Origins, m.root) {
			if seen[ref] {
				return nil, "解释只能引用命中事件"
			}
			continue
		}
		if e.Kind == "ssh.auth_success" && e.TimeUS > m.trigger.TimeUS {
			if first == nil || first.Time > e.TimeUS || first.Time == e.TimeUS && seen[ref] {
				first = f
			}
		}
		r.Timeline = append(r.Timeline, ref)
	}
	slices.SortFunc(r.Timeline, func(a, b string) int {
		x, y := m.facts[a], m.facts[b]
		return cmp.Or(cmp.Compare(x.Time, y.Time), cmp.Compare(x.DatasetID, y.DatasetID), cmp.Compare(x.Line, y.Line))
	})
	if empty != nil && first != nil {
		return nil, "成功登录查询为空的引用与已查到的后续成功登录矛盾"
	}
	switch a.Decision {
	case "related":
		if related == "" && !(start && finish) || m.trigger.Kind == "ssh.auth_failed" {
			return nil, "需关联事件引用。失败认证须核查后续成功或明确缺证"
		}
	case "later_success":
		if m.trigger.Kind != "ssh.auth_failed" || first == nil || !seen[first.Ref] {
			return nil, "请引用最早查到的同组后续成功事件，不能同时引用空结果"
		}
		related = first.Ref
	case "no_success_in_scope":
		if m.trigger.Kind != "ssh.auth_failed" || empty == nil {
			return nil, "未见成功须引用从首页查起且为空的 later_success 查询，且不能与已读事件矛盾"
		}
	case "inconclusive", "explained":
	default:
		return nil, "未知调查结论"
	}
	m.summarize(r, goal, related, empty)
	return r, ""
}
