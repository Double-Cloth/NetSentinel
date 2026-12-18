import { ruleKinds, severityNames, type RuleKind, type RuleSpec } from './types'
import { exactJSON } from '../../shared/api/client'

export function draftTemplate(type: RuleKind): RuleSpec {
  const failed = { field: 'kind', op: 'eq', value: 'ssh.auth_failed' }
  const common = {
    schema_version: 1, rule_id: '', name: '', type, severity: 'medium',
    source: 'ssh', group_by: ['source_host', 'src_ip'], window_seconds: 300,
  }
  if (type === 'distinct') return { ...common, where: failed, distinct_field: 'user.name', threshold: 3 }
  if (type === 'sequence') return { ...common, stages: [
    { stage_id: 'start', where: failed, min_count: 3 },
    { stage_id: 'finish', where: { field: 'kind', op: 'eq', value: 'ssh.auth_success' }, min_count: 1 },
  ] }
  return { ...common, where: failed, threshold: 5 }
}

function formatValue(value: unknown): string | undefined {
  if (value === undefined) return undefined
  if (typeof value === 'string') return value
  return JSON.stringify(value, (_key, item) => {
    if (!item || typeof item !== 'object' || Array.isArray(item) || exactJSON.isRawJSON?.(item)) return item
    return Object.fromEntries(Object.keys(item).sort().map(key => [key, item[key]]))
  }, 2)
}

export function ruleDifferences(before: RuleSpec, after: RuleSpec) {
  const fields: [string, (spec: RuleSpec) => unknown][] = [
    ['格式版本', s => s.schema_version], ['名称', s => s.name], ['说明', s => s.description],
    ['来源', s => s.source], ['类型', s => ruleKinds[s.type]], ['分组', s => s.group_by],
    ['窗口（秒）', s => s.window_seconds], ['严重性', s => severityNames[s.severity] ?? s.severity],
    ['谓词', s => s.where], ['阈值', s => s.threshold], ['去重字段', s => s.distinct_field],
    ['开始阶段谓词', s => s.stages?.[0]?.where], ['开始阶段阈值', s => s.stages?.[0]?.min_count],
    ['完成阶段谓词', s => s.stages?.[1]?.where], ['完成阶段阈值', s => s.stages?.[1]?.min_count],
  ]
  return fields.map(([label, read]) => ({ label, before: formatValue(read(before)), after: formatValue(read(after)) }))
    .filter(change => change.before !== change.after)
    .map(change => ({ ...change, before: change.before ?? '（未设置）', after: change.after ?? '（未设置）' }))
}
