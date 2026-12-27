package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
)

// 同一预览只有一种动作和一份理由。版本由服务端读取，模型不能指定。
type AlertBatch struct {
	Action  string        `json:"action"`
	Reason  string        `json:"reason,omitempty"`
	Targets []AlertTarget `json:"targets"`
}

type AlertTarget struct {
	ID      string `json:"id"`
	Version int64  `json:"row_version"`
}

func (w Workspace) ownership(id string) string {
	switch id {
	case "":
		return "未分配"
	case w.user.ID:
		return "本人负责"
	default:
		return "其他人负责"
	}
}

func (w Workspace) alertItem(v analysis.AlertRecord[analysis.FindingSummary]) Item {
	f := v.Finding
	label := fmt.Sprintf("%s v%d · %s · %s · %s\n%s UTC", f.RuleID, f.RuleVersion, labels[f.Severity],
		labels[v.Status], w.ownership(v.AssigneeID), time.UnixMicro(f.TriggerTimeUS).UTC().Format("2006-01-02 15:04:05"))
	return Item{Target{"alert", v.ID}, label}
}

func (w Workspace) batchPreview(alerts []analysis.AlertRecord[analysis.FindingSummary], action, reason string) Observation {
	var out Observation
	batch := AlertBatch{Action: action, Reason: reason}
	for _, v := range alerts {
		item := w.alertItem(v)
		if err := w.checkAction(v.Status, v.AssigneeID, action); err != nil {
			if err == ErrDenied {
				item.Label += " · 已跳过，当前账号无处置权限"
			} else {
				item.Label += " · 已跳过，当前状态不允许" + labels[action]
			}
		} else {
			batch.Targets = append(batch.Targets, AlertTarget{v.ID, v.RowVersion})
		}
		out.Items = append(out.Items, item)
	}
	out.Summary = fmt.Sprintf("本次仅核对以下 %d 条告警，可%s %d 条，跳过 %d 条。", len(alerts), labels[action], len(batch.Targets), len(alerts)-len(batch.Targets))
	if len(batch.Targets) > 0 {
		out.Batch = &batch
	}
	return out
}

// 本地技能直接使用同一页的版本，避免在查询和生成预览之间重新选取目标。
func (w Workspace) recentClaims(parent context.Context) (Reply, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	page, err := w.service.analysis.AlertSummaries(ctx, analysis.Filter{Status: "open", Limit: 5})
	if err != nil {
		return Reply{}, ErrQuery
	}
	out := w.batchPreview(page.Items, "claim", "")
	if page.Total == 0 {
		out.Summary = "当前没有待认领的告警。"
	} else {
		out.Summary = fmt.Sprintf("待认领共 %d 条，本次仅展示最近 %d 条。请勾选要分配给自己的告警。", page.Total, len(page.Items))
	}
	return Reply{Answer: out.Summary, Steps: []string{"list_alerts", "prepare_alert_batch"}, Items: out.Items, Batch: out.Batch}, nil
}
