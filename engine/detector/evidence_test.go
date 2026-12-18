package detector

import (
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
	"testing"
)

func TestFrozenFinding(t *testing.T) {
	cfg := rule.Config{Type: "sequence", GroupBy: []string{"source_host"}, Threshold: 5}
	e := event.Event{ID: "trigger", Index: 9, TimeUS: 999999, RawRef: event.RawRef{LineNo: 10}}
	group := []any{"gateway"}
	hit := newFinding(cfg, e, group, -1, 0, 5)
	ref := evidenceOf(e, "finish")
	group[0] = "changed"
	cfg.GroupBy[0] = "user.name"
	if hit.GroupFields[0] != "source_host" || hit.GroupValues[0] != "gateway" || hit.WindowStartUS != -1 || hit.TriggerTimeUS != ref.TimeUS || ref.StageID != "finish" || ref.RawRef.LineNo != 10 || hit.ActualCount != 5 {
		t.Fatalf("命中身份或分组发生变化：%+v %+v", hit, ref)
	}
}
