package agent

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

type Report struct {
	Decision    string   `json:"decision"`
	Summary     string   `json:"summary"`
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
		gaps = append(gaps, "未读锚点详情")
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
		gaps = append(gaps, "未读命中证据")
	}
	if goal == "related" && !context {
		gaps = append(gaps, "未查同实体上下文")
	}
	return gaps
}

func (m *memory) verify(goal string, a arguments) (*Report, string) {
	if len(m.facts) == 0 {
		return nil, "尚无真实查询，请先查证"
	}
	r := &Report{Decision: a.Decision, Refs: a.Refs, Hypothesis: a.Hypothesis, Alternative: "也可能与自动任务或正常重试有关", Check: a.Check, Missing: "现有日志无法确认操作人及其授权。"}
	if a.Hypothesis == "自动任务或配置错误" {
		r.Alternative = "也可能来自人工操作"
	}
	r.Timeline = []string{}
	anchor, rule, evidence, related, empty := false, false, false, false, false
	seen := map[string]bool{}
	for _, ref := range a.Refs {
		f := m.facts[ref]
		if f == nil || seen[ref] {
			return nil, "存在未读取、重复或无效的引用，请只使用本次观察中的事实引用"
		}
		seen[ref] = true
		anchor = anchor || ref == m.root
		rule = rule || strings.HasPrefix(ref, "R") && f.AlertID == m.anchor.ID
		if c := f.Scope; c != nil && c.Mode == "later_success" && c.Offset == 0 && !c.More && len(c.Results) == 0 {
			empty = true
		}
		if goal == "explain" && (f.Scope != nil || f.AlertID != "" && f.AlertID != m.anchor.ID) {
			return nil, "解释仅引用当前告警和命中时的规则、证据"
		}
		if e, ok := m.events[ref]; ok {
			if slices.Contains(f.Origins, m.root) {
				evidence = true
			} else if sameEntity(e, m.trigger) && e.TimeUS != m.trigger.TimeUS {
				related = true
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
	failed, success := 0, 0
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
		if e.Kind == "ssh.auth_failed" {
			failed++
		}
		if e.Kind == "ssh.auth_success" && e.TimeUS > m.trigger.TimeUS {
			success++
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
	switch a.Decision {
	case "explained":
		r.Summary = m.facts[m.root].Text
	case "related":
		if !related || m.trigger.Kind == "ssh.auth_failed" {
			return nil, "需关联事件引用。失败认证须核查后续成功或明确缺证"
		}
		r.Summary = "发现同一实体的关联活动"
	case "later_success":
		if m.trigger.Source != "ssh" || first == nil || !seen[first.Ref] || empty {
			return nil, "请引用最早查到的同组后续成功事件，不能同时引用空结果"
		}
		r.Summary = fmt.Sprintf("已读同组事件去重后，认证失败 %d 次，触发后认证成功 %d 次。首条已查成功晚 %g 秒，不能据此认定入侵", failed, success, float64(first.Time-m.trigger.TimeUS)/1e6)
	case "no_success_in_scope":
		if !empty || success > 0 {
			return nil, "未见成功须引用从首页查起且为空的 later_success 查询，且不能与已读事件矛盾"
		}
		r.Summary = "仅在已查范围内未见同组后续成功认证"
		r.Missing = "后续时间覆盖可能不足，无法排除风险。需补充日志。"
	case "inconclusive":
		r.Summary = "证据不足，暂不能得出结论"
		r.Missing = "缺少支持目标结论的可靠证据。" + strings.Join(m.gaps(goal), "、")
	}
	r.Draft = r.Summary + "。" + r.Missing + "建议" + r.Check + "。"
	return r, ""
}
