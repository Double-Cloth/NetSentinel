import { Tag } from 'antd'
import type { ReactNode } from 'react'
import { formatTime, useAPI } from '../../shared/api/business'
import { decodeExactJSON } from '../../shared/api/client'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { QueryState } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import { displayValue, fieldName, explainFinding, matchedSpec } from './explainFinding'
import { severityNames, type Finding, type PublishedRule } from './types'

export function formatGroup(values: unknown[]) {
  return values.map(value => typeof value === 'string' ? value : JSON.stringify(value)).join(' / ')
}

export function Severity({ level }: { level: string }) {
  return <Tag variant="filled" color={level === 'critical' ? 'red' : level === 'high' ? 'error' : level === 'medium' ? 'orange' : 'blue'}>{level === 'critical' ? '严重' : severityNames[level] ? severityNames[level] + '危' : level || '未知'}</Tag>
}

function GroupFields({ finding }: { finding: Finding }) {
  return finding.group_fields.map((field, index) =>
    <div key={field}><dt>{fieldName(field)}</dt><dd>{displayValue(field, finding.group_values[index])}</dd></div>)
}

// 只有正式告警读取发布版本，沙箱直接展示候选规则的命中指标。
export function AlertFinding({ finding, onNavigate }: { finding: Finding } & Pick<Navigation, 'onNavigate'>) {
  const path = `/rules/${finding.rule_id}/versions/${finding.rule_version}`
  const rule = useAPI<PublishedRule>(path, { decode: decodeExactJSON })
  const spec = matchedSpec(finding, rule.data?.snapshot)
  const { reason, impact } = explainFinding(finding, spec)
  const index = finding.evidence.findIndex(item => item.event_id === finding.trigger_event_id)
  const trigger = finding.evidence[index]
  return <FindingSummary finding={finding}>
    <QueryState {...rule} />
    {rule.data && !spec && <p role="alert">规则版本与告警记录不一致，仅展示已保存的命中信息。</p>}
    <dl className="finding-info">
      {spec && <div><dt>命中规则</dt><dd><a href={path} onClick={event => onNavigate(event, path)}>{spec.name}</a></dd></div>}
      <GroupFields finding={finding} />
      <div><dt>触发原因</dt><dd>{reason}</dd></div>
      <div><dt>可能影响</dt><dd>{impact}</dd></div>
      {trigger && <div><dt>触发位置</dt><dd>证据 {index + 1} · 原始第 {trigger.raw_ref.line_no} 行</dd></div>}
    </dl>
  </FindingSummary>
}

export function FindingSummary({ finding, children }: { finding: Finding; children?: ReactNode }) {
  return <>
    <h3 className="actions"><Severity level={finding.severity} />{finding.rule_id} · {finding.rule_version === 0 ? '候选规则' : 'v' + finding.rule_version}</h3>
    {children ?? <>
      <p>{finding.detection_type === 'distinct' ? `统计${fieldName(finding.distinct_field!)}，不同值 ${finding.actual_distinct}` : `实际计数 ${finding.actual_count}`} / 阈值 {finding.threshold}</p>
      {finding.stage_counts && <p>开始阶段 {finding.stage_counts.start ?? 0} 条，完成阶段 {finding.stage_counts.finish ?? 0} 条。</p>}
    </>}
    <dl className="finding-info">
      {!children && <GroupFields finding={finding} />}
      <div><dt>检测时段</dt><dd>{formatTime(finding.window_start_us)} 至 {formatTime(finding.window_end_us)}</dd></div>
      <div><dt>第一条证据</dt><dd>{formatTime(finding.first_evidence_time_us)} · 共 {finding.evidence.length} 条证据</dd></div>
    </dl>
    <JSONDetails title="查看检测与校验信息" value={{ reason_code: finding.reason_code, unique_values: finding.unique_values, spec_hash: finding.spec_hash, engine_semantics_version: finding.engine_semantics_version, fingerprint: finding.fingerprint, result_digest: finding.result_digest }} />
  </>
}
