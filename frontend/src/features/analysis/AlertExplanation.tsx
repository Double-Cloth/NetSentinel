import { decodeExactJSON } from '../../shared/api/client'
import { useAPI } from '../../shared/api/business'
import { QueryState } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import { displayValue, fieldName, explainFinding, matchedSpec } from './explainFinding'
import type { Finding, PublishedRule } from './types'

export function AlertExplanation({ finding, onNavigate }: { finding: Finding } & Pick<Navigation, 'onNavigate'>) {
  const path = `/rules/${finding.rule_id}/versions/${finding.rule_version}`
  const rule = useAPI<PublishedRule>(path, { decode: decodeExactJSON })
  const spec = matchedSpec(finding, rule.data?.snapshot)
  const { reason, impact } = explainFinding(finding, spec)
  const index = finding.evidence.findIndex(item => item.event_id === finding.trigger_event_id)
  const trigger = finding.evidence[index]
  return <>
    <QueryState {...rule} retry={rule.reload} />
    {rule.data && !spec && <p role="alert">规则版本与告警记录不一致，仅展示已保存的命中信息。</p>}
    <dl className="finding-info">
      {spec && <div><dt>命中规则</dt><dd><a href={path} onClick={event => onNavigate(event, path)}>{spec.name}</a></dd></div>}
      {finding.group_fields.map((field, index) => <div key={field}><dt>{fieldName(field)}</dt><dd>{displayValue(field, finding.group_values[index])}</dd></div>)}
      <div><dt>触发原因</dt><dd>{reason}</dd></div>
      <div><dt>可能影响</dt><dd>{impact}</dd></div>
      {trigger && <div><dt>触发位置</dt><dd>证据 {index + 1} · 原始第 {trigger.raw_ref.line_no} 行 · 文件 <code>{trigger.raw_ref.file_id}</code></dd></div>}
    </dl>
  </>
}
