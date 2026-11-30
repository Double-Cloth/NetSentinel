package detector

import (
	"context"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

type sequenceGroup struct {
	values []any
	items  []finding.Evidence
}

type Sequence struct {
	config      rule.Config
	compiled    rule.CompiledRule
	groups      map[string]*sequenceGroup
	refs, bytes int
}

func NewSequence(compiled rule.CompiledRule) *Sequence {
	return &Sequence{config: compiled.Config(), compiled: compiled, groups: map[string]*sequenceGroup{}}
}
func (s *Sequence) State() (int, int, int) { return len(s.groups), s.refs, s.bytes }

func (s *Sequence) expire(group *sequenceGroup, cutoff int64) {
	expired := 0
	for expired < len(group.items) && group.items[expired].TimeUS < cutoff {
		s.bytes -= evidenceBytes(group.items[expired])
		s.refs--
		group.items[expired] = finding.Evidence{}
		expired++
	}
	group.items = group.items[expired:]
}

func (s *Sequence) Prune(now int64) {
	for key, group := range s.groups {
		s.expire(group, now-s.config.WindowSeconds*1000000)
		if len(group.items) == 0 {
			delete(s.groups, key)
			s.bytes -= len(key)
		}
	}
}

func (s *Sequence) Push(ctx context.Context, e event.Event, key string, values []any) (*finding.Finding, error) {
	group := s.groups[key]
	cutoff := e.TimeUS - s.config.WindowSeconds*1000000
	if group != nil {
		s.expire(group, cutoff)
	}
	if s.compiled.MatchFinish(e) {
		if group == nil {
			return nil, nil
		}
		// finish 无论是否满足次数都消费此前 start，且自身不再作为 start。
		delete(s.groups, key)
		s.bytes -= len(key)
		s.refs -= len(group.items)
		for _, item := range group.items {
			s.bytes -= evidenceBytes(item)
		}
		if len(group.items) < s.config.Threshold {
			return nil, nil
		}
		result := &finding.Finding{
			DatasetID: e.DatasetID, RuleID: s.config.RuleID, RuleVersion: s.config.Version,
			SpecHash: s.config.SpecHash, SemanticsVersion: rule.SemanticsVersion, Severity: s.config.Severity,
			DetectionType: "sequence", GroupFields: append([]string(nil), s.config.GroupBy...), GroupValues: append([]any(nil), group.values...),
			WindowStartUS: cutoff, WindowEndUS: e.TimeUS, FirstEvidenceTimeUS: group.items[0].TimeUS, LastEvidenceTimeUS: e.TimeUS,
			TriggerEventID: e.ID, TriggerIndex: e.Index, TriggerTimeUS: e.TimeUS, ActualCount: len(group.items), Threshold: s.config.Threshold,
			StageCounts: map[string]int{"start": len(group.items), "finish": 1}, ReasonCode: "SEQUENCE_COMPLETED",
			Evidence: make([]finding.Evidence, len(group.items)+1),
		}
		for i, item := range group.items {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			result.Evidence[i] = item
		}
		result.Evidence[len(group.items)] = finding.Evidence{EventID: e.ID, EventIndex: e.Index, TimeUS: e.TimeUS, RawRef: e.RawRef, StageID: "finish"}
		if err := result.Seal(); err != nil {
			return nil, err
		}
		return result, nil
	}
	if !s.compiled.Match(e) {
		return nil, nil
	}
	if group == nil {
		group = &sequenceGroup{values: values}
		s.groups[key] = group
		s.bytes += len(key)
	}
	evidence := finding.Evidence{EventID: e.ID, EventIndex: e.Index, TimeUS: e.TimeUS, RawRef: e.RawRef, StageID: "start"}
	group.items = append(group.items, evidence)
	s.refs++
	s.bytes += evidenceBytes(evidence)
	return nil, nil
}
