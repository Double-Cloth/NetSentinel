import { formatTime } from '../../shared/api/business'
import { severityNames, type Finding } from './types'

export function FindingSummary({ finding }: { finding: Finding }) {
  return <>
    <h3>{finding.rule_id} · {finding.rule_version === 0 ? '候选规则' : 'v' + finding.rule_version} · {severityNames[finding.severity]}</h3>
    <p>{finding.detection_type === 'distinct' ? `去重字段 ${finding.distinct_field}，不同值 ${finding.actual_distinct}` : `实际计数 ${finding.actual_count}`} / 阈值 {finding.threshold}</p>
    {finding.stage_counts && <p>开始阶段 {finding.stage_counts.start ?? 0} 条，完成阶段 {finding.stage_counts.finish ?? 0} 条。</p>}
    <p>{finding.group_fields.map((field, index) => `${field} = ${String(finding.group_values[index])}`).join('；')}</p>
    <p>闭合窗口 [{formatTime(finding.window_start_us)}, {formatTime(finding.window_end_us)}]；第一条证据 {formatTime(finding.first_evidence_time_us)}，共 {finding.evidence.length} 条证据。</p>
    <details><summary>检测解释与结果身份</summary><pre>{JSON.stringify({ reason_code: finding.reason_code, unique_values: finding.unique_values, spec_hash: finding.spec_hash, engine_semantics_version: finding.engine_semantics_version, fingerprint: finding.fingerprint, result_digest: finding.result_digest }, null, 2)}</pre></details>
  </>
}
