package detector

import (
	"github.com/Double-Cloth/NetSentinel/engine/event"
	"github.com/Double-Cloth/NetSentinel/engine/finding"
	"github.com/Double-Cloth/NetSentinel/engine/rule"
)

func evidenceOf(e event.Event, stage string) finding.Evidence {
	return finding.Evidence{EventID: e.ID, EventIndex: e.Index, TimeUS: e.TimeUS, RawRef: e.RawRef, StageID: stage}
}

func evidenceBytes(e finding.Evidence) int {
	return len(e.EventID) + len(e.RawRef.FileID) + len(e.RawRef.RawHash)
}

// 统一固定身份和窗口，复制分组以免后续回收影响已输出的命中。
// 检测器补充各自的证据、计数与原因后再封存摘要。
func newFinding(cfg rule.Config, trigger event.Event, values []any, cutoff, first int64, count int) *finding.Finding {
	return &finding.Finding{
		DatasetID: trigger.DatasetID, RuleID: cfg.RuleID, RuleVersion: cfg.Version,
		SpecHash: cfg.SpecHash, SemanticsVersion: rule.SemanticsVersion,
		Severity: cfg.Severity, DetectionType: cfg.Type,
		GroupFields: append([]string(nil), cfg.GroupBy...), GroupValues: append([]any(nil), values...),
		WindowStartUS: cutoff, WindowEndUS: trigger.TimeUS, FirstEvidenceTimeUS: first, LastEvidenceTimeUS: trigger.TimeUS,
		TriggerEventID: trigger.ID, TriggerIndex: trigger.Index, TriggerTimeUS: trigger.TimeUS,
		ActualCount: count, Threshold: cfg.Threshold,
	}
}
