package detector

import (
	"context"
	"sort"

	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

type distinctValue struct {
	value any
	count int
}
type distinctItem struct {
	evidence finding.Evidence
	key      string
}
type distinctGroup struct {
	expiry groupExpiry
	values []any
	items  []distinctItem
	counts map[string]distinctValue
	armed  bool
}

type Distinct struct {
	config      rule.Config
	groups      map[string]*distinctGroup
	queue       expiryQueue
	refs, bytes int
}

func NewDistinct(config rule.Config) *Distinct {
	return &Distinct{config: config, groups: map[string]*distinctGroup{}}
}
func (d *Distinct) State() (int, int, int) { return len(d.groups), d.refs, d.bytes }

func (d *Distinct) expire(group *distinctGroup, cutoff int64) {
	expired := 0
	for expired < len(group.items) && group.items[expired].evidence.TimeUS < cutoff {
		item := group.items[expired]
		value := group.counts[item.key]
		value.count--
		if value.count == 0 {
			delete(group.counts, item.key)
			d.bytes -= len(item.key)
		} else {
			group.counts[item.key] = value
		}
		d.bytes -= evidenceBytes(item.evidence) + len(item.key)
		d.refs--
		group.items[expired] = distinctItem{}
		expired++
	}
	group.items = group.items[expired:]
	if len(group.counts) < d.config.Threshold {
		group.armed = true
	}
}

func (d *Distinct) Prune(now int64) {
	cutoff := now - d.config.WindowSeconds*1000000
	d.queue.prune(cutoff, func(key string) (int64, bool) {
		group := d.groups[key]
		d.expire(group, cutoff)
		if len(group.items) == 0 {
			delete(d.groups, key)
			d.bytes -= len(key)
			return 0, false
		}
		return group.items[0].evidence.TimeUS, true
	})
}

func (d *Distinct) Push(ctx context.Context, e event.Event, key string, values []any) (*finding.Finding, error) {
	value, exists := e.Field(d.config.DistinctField)
	if !exists || value == "" {
		return nil, nil
	}
	raw, err := rule.CanonicalJSON(value)
	if err != nil {
		return nil, err
	}
	valueKey := string(raw)
	group := d.groups[key]
	if group == nil {
		group = &distinctGroup{values: groupValues(d.config, e, values), counts: map[string]distinctValue{}, armed: true}
		d.queue.add(&group.expiry, key, e.TimeUS)
		d.groups[key] = group
		d.bytes += len(key)
	}
	cutoff := e.TimeUS - d.config.WindowSeconds*1000000
	d.expire(group, cutoff)
	stored := group.counts[valueKey]
	if stored.count == 0 {
		d.bytes += len(valueKey)
		stored.value = value
	}
	stored.count++
	group.counts[valueKey] = stored
	evidence := evidenceOf(e, "")
	group.items = append(group.items, distinctItem{evidence: evidence, key: valueKey})
	d.refs++
	d.bytes += evidenceBytes(evidence) + len(valueKey)
	if len(group.counts) < d.config.Threshold || !group.armed {
		return nil, nil
	}
	group.armed = false
	result := newFinding(d.config, e, group.values, cutoff, group.items[0].evidence.TimeUS, len(group.items))
	result.ReasonCode = "DISTINCT_THRESHOLD_ENTERED"
	result.DistinctField = d.config.DistinctField
	result.ActualDistinct = len(group.counts)
	result.UniqueValues = make([]any, 0, len(group.counts))
	result.Evidence = make([]finding.Evidence, len(group.items))
	for i, item := range group.items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result.Evidence[i] = item.evidence
	}
	keys := make([]string, 0, len(group.counts))
	for k := range group.counts {
		keys = append(keys, k)
	}
	// 按类型化值的规范 JSON 排序，避免 map 迭代顺序影响重放摘要。
	sort.Strings(keys)
	for _, k := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result.UniqueValues = append(result.UniqueValues, group.counts[k].value)
	}
	if err := result.Seal(); err != nil {
		return nil, err
	}
	return result, nil
}
