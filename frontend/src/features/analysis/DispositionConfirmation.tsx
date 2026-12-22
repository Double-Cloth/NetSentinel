import type { Alert } from './types'
import { formatGroup } from './FindingSummary'

export function DispositionConfirmation({ alert, action, reason }: {
  alert: Alert; action: 'close' | 'false_positive'; reason: string
}) {
  return <>
    <p>确定{action === 'close' ? '关闭告警' : '标记误报'}？提交后无法重新打开此告警，请核对下列信息。</p>
    <dl className="finding-info">
      <div><dt>来源主机</dt><dd>{alert.source_host}</dd></div>
      <div><dt>命中规则</dt><dd>{alert.finding.rule_id} v{alert.finding.rule_version} · {alert.rule_name}</dd></div>
      <div><dt>分组</dt><dd>{formatGroup(alert.finding.group_values)}</dd></div>
      <div><dt>当前负责人</dt><dd>{alert.assignee_username || '未认领'}</dd></div>
      <div><dt>处置理由</dt><dd className="action-reason">{reason}</dd></div>
    </dl>
  </>
}
