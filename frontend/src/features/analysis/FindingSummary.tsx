import { Tag } from 'antd'
import type { ReactNode } from 'react'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { formatTime } from '../../shared/api/business'
import { severityNames, type Finding } from './types'

export function Severity({ level }: { level: string }) {
  return <Tag variant="filled" color={level === 'critical' ? 'red' : level === 'high' ? 'error' : level === 'medium' ? 'orange' : 'blue'}>{level === 'critical' ? '严重' : severityNames[level] ? severityNames[level] + '危' : level || '未知'}</Tag>
}

export function FindingSummary({ finding, children }: { finding: Finding; children?: ReactNode }) {
  return <>
    <h3 className="actions"><Severity level={finding.severity} />{finding.rule_id} · {finding.rule_version === 0 ? '候选规则' : 'v' + finding.rule_version}</h3>
    {children ?? <>
      <p>{finding.detection_type === 'distinct' ? `去重字段 ${finding.distinct_field}，不同值 ${finding.actual_distinct}` : `实际计数 ${finding.actual_count}`} / 阈值 {finding.threshold}</p>
      {finding.stage_counts && <p>开始阶段 {finding.stage_counts.start ?? 0} 条，完成阶段 {finding.stage_counts.finish ?? 0} 条。</p>}
    </>}
    <dl className="finding-info">
      {!children && finding.group_fields.map((field, index) => <div key={field}><dt><code>{field}</code></dt><dd>{String(finding.group_values[index])}</dd></div>)}
      <div><dt>闭合窗口</dt><dd>[{formatTime(finding.window_start_us)}, {formatTime(finding.window_end_us)}]</dd></div>
      <div><dt>第一条证据</dt><dd>{formatTime(finding.first_evidence_time_us)} · 共 {finding.evidence.length} 条证据</dd></div>
    </dl>
    <JSONDetails title="检测解释与结果身份" value={{ reason_code: finding.reason_code, unique_values: finding.unique_values, spec_hash: finding.spec_hash, engine_semantics_version: finding.engine_semantics_version, fingerprint: finding.fingerprint, result_digest: finding.result_digest }} />
  </>
}
