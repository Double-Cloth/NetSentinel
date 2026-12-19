package detector

import (
	"context"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

type sequenceGroup struct {
	expiry groupExpiry
	values []any
	items  []finding.Evidence
}

type Sequence struct {
	config      rule.Config
	compiled    rule.CompiledRule
	groups      map[string]*sequenceGroup
	queue       expiryQueue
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
	cutoff := now - s.config.WindowSeconds*1000000
	s.queue.prune(cutoff, func(key string) (int64, bool) {
		group := s.groups[key]
		s.expire(group, cutoff)
		if len(group.items) == 0 {
			delete(s.groups, key)
			s.bytes -= len(key)
			return 0, false
		}
		return group.items[0].TimeUS, true
	})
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
		s.queue.remove(&group.expiry)
		delete(s.groups, key)
		s.bytes -= len(key)
		s.refs -= len(group.items)
		for _, item := range group.items {
			s.bytes -= evidenceBytes(item)
		}
		if len(group.items) < s.config.Threshold {
			return nil, nil
		}
		result := newFinding(s.config, e, group.values, cutoff, group.items[0].TimeUS, len(group.items))
		result.ReasonCode = "SEQUENCE_COMPLETED"
		result.StageCounts = map[string]int{"start": len(group.items), "finish": 1}
		result.Evidence = make([]finding.Evidence, len(group.items)+1)
		for i, item := range group.items {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			result.Evidence[i] = item
		}
		result.Evidence[len(group.items)] = evidenceOf(e, "finish")
		if err := result.Seal(); err != nil {
			return nil, err
		}
		return result, nil
	}
	if !s.compiled.Match(e) {
		return nil, nil
	}
	if group == nil {
		group = &sequenceGroup{values: groupValues(s.config, e, values)}
		s.queue.add(&group.expiry, key, e.TimeUS)
		s.groups[key] = group
		s.bytes += len(key)
	}
	evidence := evidenceOf(e, "start")
	group.items = append(group.items, evidence)
	s.refs++
	s.bytes += evidenceBytes(evidence)
	return nil, nil
}
