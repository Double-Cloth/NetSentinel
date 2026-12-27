package agent

import (
	"fmt"
	"slices"
	"strings"
)

// 查询为空仅说明已查范围。来源的末条记录未到窗口末端时，保留补查入口。
func (m *memory) outcome(r *Report) (string, string) {
	switch r.Decision {
	case "inconclusive":
		return "inconclusive", "仍需核查"
	case "no_success_in_scope":
		for _, ref := range r.Refs {
			if c := m.facts[ref].Scope; c.emptySuccess() && c.Last < c.To {
				return "inconclusive", "待补充日志"
			}
		}
		return "succeeded", "已查范围内未见后续成功登录"
	}
	return "succeeded", "报告已核验"
}

func interval(us int64) string {
	if us > 0 && us < 1000 {
		return fmt.Sprintf("%d 微秒", us)
	}
	if us > 0 && us%60_000_000 == 0 {
		return fmt.Sprintf("%d 分钟", us/60_000_000)
	}
	return fmt.Sprintf("%g 秒", float64(us)/1e6)
}

// 命中经过只用原告警的快照和已核对的命中事件。补充查询中的失败不计入触发次数。
func (m *memory) incident(r *Report) string {
	f := m.anchor.Finding
	invalidUser, _ := m.trigger.Field("ssh.invalid_user")
	window := interval(f.WindowEndUS - f.WindowStartUS)
	matched, failed := 0, 0
	trigger, same, notFound := false, true, false
	for _, ref := range r.Timeline {
		if !slices.Contains(m.facts[ref].Origins, m.root) {
			continue
		}
		e := m.events[ref]
		matched++
		same = same && sameEntity(e, m.trigger)
		trigger = trigger || e.ID == m.trigger.ID
		if e.Kind == "ssh.auth_failed" {
			failed++
		}
		notFound = notFound || e.HTTP != nil && e.HTTP.Status == 404
	}
	if matched == 0 {
		return "本次调查尚未核对到触发告警的事件。"
	}
	if f.DetectionType == "distinct" {
		switch f.DistinctField {
		case "user.name":
			return fmt.Sprintf("%s内的登录尝试涉及 %d 个不同账户，达到了告警阈值。", window, f.ActualDistinct)
		case "http.path":
			text := fmt.Sprintf("%s内的请求涉及 %d 个不同路径，触发了告警。", window, f.ActualDistinct)
			if notFound {
				text += "已核对的请求中出现了 HTTP 404。"
			}
			return text
		}
	}
	switch {
	case trigger && m.trigger.Kind == "ssh.auth_success":
		if same && failed > 0 && failed == matched-1 && matched == len(f.Evidence) {
			return fmt.Sprintf("%s内，同一 IP 通过 SSH 登录同一账户时先后失败了 %d 次，随后登录成功，触发了告警。", window, failed)
		}
		if same && failed > 0 {
			return "同一来源尝试登录该账户，先有 SSH 登录失败记录，随后登录成功并触发了告警。"
		}
		return "一次 SSH 登录成功触发了告警。"
	case trigger && invalidUser == true:
		return "SSH 登录失败触发了告警，日志显示这次尝试使用了无效账户。"
	case failed == matched && same && matched == len(f.Evidence):
		return fmt.Sprintf("%s内，同一 IP 尝试通过 SSH 登录同一账户，失败了 %d 次，触发了告警。", window, failed)
	case failed > 0:
		return "命中记录中出现了 SSH 登录失败。"
	case m.trigger.HTTP != nil:
		return fmt.Sprintf("网站访问触发了告警，触发请求返回 HTTP %d。", m.trigger.HTTP.Status)
	default:
		return fmt.Sprintf("%s内的活动达到了规则的触发条件。", window)
	}
}

func (m *memory) activity(ref string) string {
	e := m.events[ref]
	delta := e.TimeUS - m.trigger.TimeUS
	when := interval(delta) + "后"
	if delta < 0 {
		when = "告警前 " + interval(-delta)
	}
	if e.HTTP != nil {
		return fmt.Sprintf("%s，同一来源的另一次请求返回 HTTP %d。", when, e.HTTP.Status)
	}
	return fmt.Sprintf("%s，同一来源对该账户的另一次登录%s。", when, map[string]string{"ssh.auth_success": "成功", "ssh.auth_failed": "失败"}[e.Kind])
}

func (m *memory) summarize(r *Report, goal, related string, empty *coverage) {
	r.Summary = m.incident(r)
	switch r.Decision {
	case "later_success":
		r.Summary += interval(m.events[related].TimeUS-m.trigger.TimeUS) + "后，同一来源使用该账户登录成功。"
	case "related":
		if related != "" {
			r.Summary += m.activity(related)
		}
	case "no_success_in_scope":
		if empty.Last <= m.trigger.TimeUS {
			r.Missing = "现有日志止于告警触发时，未覆盖后续时段，无法判断之后是否登录成功。"
		} else if empty.Last < empty.To {
			r.Summary += "已查记录中未发现同一来源成功登录该账户。"
			r.Missing = "最新日志止于告警后 " + interval(empty.Last-m.trigger.TimeUS) + "，未覆盖整个查询时段。"
		} else {
			r.Summary += "在告警后 15 分钟的已入库记录中，未发现同一来源成功登录该账户。"
			r.Missing = "首末记录不能保证日志连续，仍需核对采集是否有遗漏。"
		}
	case "inconclusive":
		r.Missing = "尚未确认告警前后是否存在关联行为。"
		if goal == "explain" {
			r.Missing = "尚未核实规则命中原因。"
		} else if m.trigger.Kind == "ssh.auth_failed" {
			r.Missing = "尚未核实同一来源在失败后是否成功登录该账户。"
		}
		if gaps := m.gaps(goal); len(gaps) > 0 {
			r.Missing = strings.Join(gaps, "、") + "。"
		}
		r.Check = "请核对原始日志与命中时的规则，再重试调查。"
		if goal == "related" {
			r.Check = "请补查告警前后各 15 分钟的同一来源记录，核对原始行后再重试调查。"
		}
		r.Hypothesis = ""
		r.Draft = r.Summary + r.Missing + r.Check
		return
	}
	multiAccount := m.anchor.Finding.DistinctField == "user.name" && m.anchor.Finding.ActualDistinct > 1
	invalidUser, _ := m.trigger.Field("ssh.invalid_user")
	switch {
	case m.trigger.HTTP != nil:
		r.Impact = "短时间内的集中访问可能来自自动程序，也可能是正常业务流量。"
		r.Check = "对照访问记录和发布计划核对请求路径、响应码及来源。若流量异常，交由站点负责人复核访问策略。"
		if m.trigger.HTTP.Status == 404 {
			r.Impact = "失效链接或路径探测都可能产生这类请求。仅凭响应码无法判断访问意图。"
			r.Check = "先核对页面链接和近期发布，修复失效路径。若请求与业务无关且持续出现，请站点负责人复核来源和限流策略。"
		}
	case r.Decision == "later_success" || m.trigger.Kind == "ssh.auth_success":
		r.Impact = "可能是本人登录，也可能是他人使用了有效凭据。日志无法确认操作人身份，若登录未经授权，账户下的文件和服务可能受到影响。"
		r.Check = "先向账户持有人核实登录时间和来源。若确认未经授权，按应急流程上报，核查登录后的操作，终止异常会话并更换受影响的凭据。"
	case multiAccount:
		r.Impact = "可能是批量任务配置错误，也可能有人在尝试不同账户。"
		r.Check = "核对来源与批量任务，逐一排查涉及账户的后续登录。如发现未经授权的访问，按应急流程上报。"
	case invalidUser == true:
		r.Impact = "可能有任务仍在使用已停用的账户，也可能有人在试探账户名。"
		r.Check = "核对来源主机上的任务和近期账户变更，修正过期配置。若尝试持续且来源不明，请管理员复核访问策略。"
	default:
		r.Impact = "可能是用户输错密码、自动任务仍在使用旧凭据，也可能有人在尝试猜测密码。"
		if r.Hypothesis == "自动任务或配置错误" || r.Check == "复核规则与业务基线" {
			r.Check = "先核对自动任务的执行时间和凭据，再向账户持有人确认来源。"
		} else {
			r.Check = "先向账户持有人核对来源，再检查自动任务的凭据。"
		}
		r.Check += "若失败持续且来源不明，请管理员复核访问策略。"
	}
	if multiAccount && goal == "related" {
		r.Missing += "关联查询仅针对触发告警的账户，其他账户仍需逐一核查。"
	}
	if r.Decision == "no_success_in_scope" && empty.Last < empty.To {
		followUp := "请补充告警后 15 分钟的日志，待同一来源采集完成后重试调查。"
		if empty.Source == "补录批次" {
			followUp = "请补充告警后 15 分钟的日志，单独核对同一来源和账户。重试只会查询原补录批次。"
		}
		r.Check = followUp + r.Check
	}
	r.Draft = r.Summary + r.Impact + r.Missing + r.Check
}
