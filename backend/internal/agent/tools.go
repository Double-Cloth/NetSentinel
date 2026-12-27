package agent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

type Fact struct {
	Ref       string            `json:"ref"`
	Text      string            `json:"text"`
	AlertID   string            `json:"alert_id,omitempty"`
	EventID   string            `json:"event_id,omitempty"`
	DatasetID string            `json:"dataset_id,omitempty"`
	Line      int64             `json:"line_no,omitempty"`
	Time      int64             `json:"time_us"`
	Stages    map[string]string `json:"stages,omitempty"`
	RuleHash  string            `json:"spec_hash,omitempty"`
	Kind      string            `json:"kind,omitempty"`
	Origins   []string          `json:"origins,omitempty"`
	Scope     *coverage         `json:"scope,omitempty"`
}

type coverage struct {
	Mode    string            `json:"mode"`
	Source  string            `json:"source"`
	From    int64             `json:"from_us"`
	To      int64             `json:"to_us"`
	First   int64             `json:"first_event_us"`
	Last    int64             `json:"last_event_us"`
	Offset  int               `json:"offset"`
	More    bool              `json:"has_more"`
	Results []string          `json:"results"`
	Alerts  map[string]string `json:"alerts,omitempty"`
}

// 只在本轮调查内保留原对象。模型看到别名，持久化记录只保留核对所需的引用。
type memory struct {
	service       *analysis.Service
	root, tag     string
	aliases       map[string]string
	counters      map[string]int
	allowed       map[string]string
	facts         map[string]*Fact
	anchor        analysis.Alert
	trigger       event.Event
	triggerOffset int
	events        map[string]event.Event
}

func newMemory(s *analysis.Service, id string) *memory {
	tag := rand.Text()[:10]
	ref := "A1_" + tag
	return &memory{service: s, root: ref, tag: tag, aliases: map[string]string{}, counters: map[string]int{"A": 1}, allowed: map[string]string{ref: id}, facts: map[string]*Fact{}, events: map[string]event.Event{}}
}

func (m *memory) alias(prefix, value string) string {
	key := prefix + ":" + value
	if r := m.aliases[key]; r != "" {
		return r
	}
	m.counters[prefix]++
	r := fmt.Sprintf("%s%d_%s", prefix, m.counters[prefix], m.tag)
	m.aliases[key] = r
	return r
}

func (m *memory) load(ctx context.Context) error {
	if m.anchor.ID != "" {
		return nil
	}
	a, err := m.service.Alert(ctx, m.allowed[m.root])
	if err != nil {
		return err
	}
	for i, e := range a.Finding.Evidence {
		if e.EventID != a.Finding.TriggerEventID {
			continue
		}
		p, err := m.service.Evidence(ctx, a.ID, analysis.Filter{Limit: 1, Offset: i})
		if err != nil || len(p.Items) != 1 {
			return errRead
		}
		trigger := p.Items[0].Event
		if trigger.Validate() != nil || trigger.SourceHost != a.SourceHost || trigger.TimeUS != a.Finding.TriggerTimeUS {
			return errRead
		}
		m.anchor, m.trigger, m.triggerOffset = a, trigger, i/10*10
		return nil
	}
	return errRead
}

func (m *memory) event(e event.Event, origin, stage string) object {
	ref := m.alias("E", e.ID)
	f := m.facts[ref]
	if f == nil {
		f = &Fact{Ref: ref, EventID: e.ID, DatasetID: e.DatasetID, Line: e.RawRef.LineNo, Time: e.TimeUS, Kind: e.Kind, Text: map[string]string{"ssh.auth_success": "认证成功", "ssh.auth_failed": "认证失败", "http.access": "HTTP 访问"}[e.Kind]}
		m.facts[ref] = f
		m.events[ref] = e
	}
	if !slices.Contains(f.Origins, origin) {
		f.Origins = append(f.Origins, origin)
		if stage != "" {
			if f.Stages == nil {
				f.Stages = map[string]string{}
			}
			f.Stages[origin] = stage
		}
	}
	item := object{"ref": ref, "batch": m.alias("B", e.DatasetID), "line": f.Line, "stage": stage, "time_us": e.TimeUS, "kind": e.Kind, "host": m.alias("H", e.SourceHost), "ip": m.alias("I", e.SrcIP)}
	if e.User != nil {
		item["account"] = m.alias("U", e.User.Name)
	}
	if e.HTTP != nil {
		item["status"] = e.HTTP.Status
	}
	return item
}

var errRead = errors.New("业务数据读取或一致性校验失败")
var errRef = errors.New("请使用本次已授权的告警引用，关联查询仅限锚点")
var errMode = errors.New("当前不是 SSH 事件，请换用适用的查询条件")

func (m *memory) query(ctx context.Context, name string, a arguments) (object, int, error) {
	id, ok := m.allowed[a.Alert]
	if !ok {
		return nil, 0, errRef
	}
	if err := m.load(ctx); err != nil {
		return nil, 0, errRead
	}
	if name == "find_related_alerts" || name == "search_context_events" {
		if a.Alert != m.root {
			return nil, 0, errRef
		}
		return m.context(ctx, a)
	}
	alert := m.anchor
	if a.Alert != m.root {
		var err error
		alert, err = m.service.Alert(ctx, id)
		if err != nil || alert.SourceHost != m.trigger.SourceHost {
			return nil, 0, errRead
		}
	}
	f := alert.Finding
	switch name {
	case "get_alert":
		group := object{}
		for i, k := range f.GroupFields {
			if i >= len(f.GroupValues) || event.FieldType(m.trigger.Source, k) == "" {
				return nil, 0, errRead
			}
			prefix := map[string]string{"source_host": "H", "src_ip": "I", "user.name": "U"}[k]
			if prefix == "" {
				prefix = "G"
			}
			group[k] = m.alias(prefix, fmt.Sprint(f.GroupValues[i]))
		}
		m.facts[a.Alert] = &Fact{Ref: a.Alert, AlertID: id, Time: f.TriggerTimeUS, Text: fmt.Sprintf("%s v%d · %s 命中，计数 %d，证据 %d 条", f.RuleID, f.RuleVersion, f.DetectionType, f.ActualCount, len(f.Evidence))}
		return object{"ref": a.Alert, "type": f.DetectionType, "time_us": f.TriggerTimeUS, "count": f.ActualCount, "distinct": f.ActualDistinct, "evidence_count": len(f.Evidence), "version": f.RuleVersion, "group": group}, 1, nil
	case "get_rule_version":
		v, err := m.service.Version(ctx, f.RuleID, f.RuleVersion)
		if err != nil || v.Snapshot.SpecHash != f.SpecHash {
			return nil, 0, errRead
		}
		compiled, err := rule.Compile(v.Snapshot)
		var spec rule.Spec
		if err != nil || compiled.Config().RuleID != f.RuleID || json.Unmarshal(v.Snapshot.Spec, &spec) != nil {
			return nil, 0, errRead
		}
		ref := m.alias("R", id)
		stages := map[string]int{}
		for _, s := range spec.Stages {
			stages[s.StageID] = s.MinCount
		}
		m.facts[ref] = &Fact{Ref: ref, AlertID: id, RuleHash: f.SpecHash, Text: fmt.Sprintf("%s v%d · %d 秒窗口，阈值 %d", f.RuleID, f.RuleVersion, spec.WindowSeconds, compiled.Config().Threshold)}
		return object{"ref": ref, "type": spec.Type, "version": f.RuleVersion, "window_seconds": spec.WindowSeconds, "threshold": spec.Threshold, "stages": stages, "distinct_field": spec.DistinctField, "group_by": spec.GroupBy}, 1, nil
	case "list_evidence":
		page, err := m.service.Evidence(ctx, id, analysis.Filter{Limit: 10, Offset: *a.Offset})
		if err != nil {
			return nil, 0, errRead
		}
		if len(page.Items) > 0 && m.facts[a.Alert] == nil {
			m.facts[a.Alert] = &Fact{Ref: a.Alert, AlertID: id, Time: f.TriggerTimeUS, Text: fmt.Sprintf("%s v%d · 已核对命中证据", f.RuleID, f.RuleVersion)}
		}
		items := []object{}
		for _, x := range page.Items {
			if x.Event.Validate() != nil || x.Event.SourceHost != m.trigger.SourceHost || (id != m.anchor.ID && !sameEntity(x.Event, m.trigger)) {
				return nil, 0, errRead
			}
			items = append(items, m.event(x.Event, a.Alert, x.StageID))
		}
		data := object{"items": items, "offset": page.Offset, "has_more": page.HasMore, "alert": a.Alert}
		if a.Alert == m.root {
			data["trigger_kind"] = m.trigger.Kind
			if m.triggerOffset <= maxInvestigationOffset {
				data["trigger_offset"] = m.triggerOffset
			}
		}
		return data, len(items), nil
	}
	return nil, 0, errRef
}

func sameEntity(x, y event.Event) bool {
	return x.SourceHost == y.SourceHost && x.Source == y.Source && x.SrcIP == y.SrcIP && ((x.User == nil && y.User == nil) || (x.User != nil && y.User != nil && x.User.Name == y.User.Name))
}

func (m *memory) context(ctx context.Context, a arguments) (object, int, error) {
	if a.Mode == "" {
		a.Mode = "related"
	}
	if a.Mode == "later_success" && m.trigger.Source != "ssh" {
		return nil, 0, errMode
	}
	p, err := m.service.InvestigationContext(ctx, m.anchor, m.trigger, a.Mode, *a.Offset)
	if err != nil {
		return nil, 0, errRead
	}
	ref := m.alias("Q", fmt.Sprintf("%s/%d/%d", a.Mode, *a.Offset, len(m.facts)))
	t := m.trigger.TimeUS
	span := (15 * time.Minute).Microseconds()
	c := &coverage{Mode: a.Mode, Source: "补录批次", From: t - span, To: t + span, First: p.First, Last: p.Last, Offset: *a.Offset, More: p.More, Results: []string{}}
	if p.Collected {
		c.Source = "同一采集来源和受控代次"
	}
	switch a.Mode {
	case "before":
		c.To = t - 1
	case "after", "later_success":
		c.From = t + 1
	}
	items := []object{}
	for _, id := range p.Alerts {
		r := m.alias("A", id)
		m.allowed[r] = id
		c.Results = append(c.Results, r)
		items = append(items, object{"alert": r})
	}
	for _, e := range p.Events {
		if !sameEntity(e, m.trigger) {
			return nil, 0, errRead
		}
		item := m.event(e, ref, "")
		c.Results = append(c.Results, item["ref"].(string))
		items = append(items, item)
	}
	label := map[string]string{"before": "此前事件", "after": "后续事件", "later_success": "后续成功认证", "related": "关联告警"}[a.Mode]
	local := *c
	if len(p.Alerts) > 0 {
		local.Alerts = map[string]string{}
		for _, r := range c.Results {
			local.Alerts[r] = m.allowed[r]
		}
	}
	m.facts[ref] = &Fact{Ref: ref, Text: fmt.Sprintf("%s · %s，本页 %d 条", c.Source, label, len(items)), Scope: &local}
	return object{"ref": ref, "items": items, "scope": c}, len(items), nil
}
