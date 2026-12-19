import { decodeExactJSON } from '../../shared/api/client'
import { hasDuplicateFields } from '../../shared/api/jsonFields'
import { draftTemplate } from './ruleSpec'
import type { RuleKind, RuleSpec } from './types'

export const examples = [
  { label: 'SSH · 密集登录失败', hint: '5 分钟内，同一 IP 在同一主机登录失败 5 次。', spec: draftTemplate('count') },
  { label: 'SSH · 多账号尝试', hint: '5 分钟内，同一 IP 在同一主机尝试登录 3 个不同账号且均失败。', spec: draftTemplate('distinct') },
  { label: 'SSH · 失败后成功', hint: '5 分钟内，同一 IP 在同一主机先失败至少 3 次，再成功登录。', spec: draftTemplate('sequence') },
  { label: 'Nginx · 路径探测', hint: '5 分钟内，同一 IP 访问同一主机的 10 个不同路径，均返回 404。',
    spec: { ...draftTemplate('distinct'), source: 'nginx', where: { field: 'http.status', op: 'eq', value: 404 },
      distinct_field: 'http.path', threshold: 10 } },
  { label: 'Nginx · 服务异常', hint: '1 分钟内，同一主机出现 10 次状态码不低于 500 的响应。',
    spec: { ...draftTemplate('count'), source: 'nginx', where: { field: 'http.status', op: 'gte', value: 500 },
      group_by: ['source_host'], threshold: 10, window_seconds: 60, severity: 'high' } },
]

export interface Term { field: string; op: string; value: string | boolean | number | null }
export type Predicate = Term | { all: Term[] } | { any: Term[] }

export function fieldsFor(source: string) {
  const groups = ['source_host', 'src_ip', ...(source === 'ssh' ? ['user.name'] : ['http.method', 'http.path', 'http.status'])]
  const distinct = [...groups, 'kind', source === 'ssh' ? 'ssh.auth_method' : 'http.bytes_sent']
  return { groups, distinct, fields: source === 'ssh' ? [...distinct, 'ssh.invalid_user'] : distinct }
}

export function operatorsFor(field: string) {
  const common = { eq: '等于', neq: '不等于' }
  if (field === 'http.status' || field === 'http.bytes_sent') return { ...common, gt: '大于', gte: '至少', lt: '小于', lte: '至多' }
  if (field === 'ssh.invalid_user' || field === 'kind') return common
  return { ...common, prefix: '开头为', regex: '匹配正则' }
}

export function defaultTerm(source: string, field = 'kind'): Term {
  const value = field === 'kind' ? (source === 'ssh' ? 'ssh.auth_failed' : 'http.access')
    : field === 'ssh.invalid_user' ? true : field === 'http.status' ? 404 : field === 'http.bytes_sent' ? 0 : ''
  return { field, op: 'eq', value }
}

// 切换统计方式时保留首个条件和次数，切换来源时重建来源专属字段。
export function changeDetection(spec: RuleSpec, source: string, type: RuleKind): RuleSpec {
  const { where, threshold, stages, distinct_field, ...base } = spec
  const same = source === spec.source
  const first = same ? stages?.[0].where ?? where : defaultTerm(source, source === 'ssh' ? 'kind' : 'http.status')
  const count = stages?.[0].min_count ?? threshold ?? 1
  const common = { ...base, source, type, group_by: same ? spec.group_by : ['source_host', 'src_ip'] }
  if (type === 'sequence') return { ...common, stages: [
    { stage_id: 'start', where: first, min_count: count },
    { stage_id: 'finish', where: source === 'ssh' ? { field: 'kind', op: 'eq', value: 'ssh.auth_success' }
      : { field: 'http.status', op: 'eq', value: 200 }, min_count: 1 },
  ] }
  return { ...common, where: first, threshold: count, ...(type === 'distinct' && {
    distinct_field: same && distinct_field ? distinct_field : (source === 'ssh' ? 'user.name' : 'http.path'),
  }) }
}

// 只让表单接管能完整表达的结构。其余规则一直使用原始 JSON 校验、试跑和保存。
export function readFormSpec(raw: string): RuleSpec | undefined {
  let spec: RuleSpec
  try { spec = decodeExactJSON(raw) as RuleSpec } catch { return }
  if (!spec || spec.schema_version !== 1 || !['ssh', 'nginx'].includes(spec.source)
    || !['count', 'distinct', 'sequence'].includes(spec.type) || typeof spec.rule_id !== 'string'
    || typeof spec.name !== 'string' || (spec.description !== undefined && typeof spec.description !== 'string')
    || !['low', 'medium', 'high', 'critical'].includes(spec.severity)) return

  const keys = ['schema_version', 'rule_id', 'name', 'description', 'source', 'type', 'severity', 'group_by',
    'window_seconds', 'where', 'threshold', 'distinct_field', 'stages']
  if (Object.keys(spec).some(key => !keys.includes(key))) return
  const { groups, distinct, fields } = fieldsFor(spec.source)
  const number = (value: unknown) => value === null || Number.isSafeInteger(value)
  const term = (item: Term) => {
    if (!item || Object.keys(item).length !== 3 || !fields.includes(item.field) || typeof item.op !== 'string'
      || !Object.hasOwn(operatorsFor(item.field), item.op)) return false
    const sample = defaultTerm(spec.source, item.field).value
    return typeof sample === 'number' ? number(item.value) : typeof item.value === typeof sample
  }
  function predicate(value: unknown) {
    if (!value || typeof value !== 'object') return false
    const node = value as Predicate
    if ('field' in node) return term(node)
    const items = 'all' in node ? node.all : node.any
    return Object.keys(node).length === 1 && Array.isArray(items) && items.length > 0 && items.every(term)
  }
  if (!number(spec.window_seconds) || !Array.isArray(spec.group_by) || !spec.group_by.every(key => groups.includes(key))
    || new Set(spec.group_by).size !== spec.group_by.length) return
  if (spec.type === 'sequence') {
    const stages = spec.stages
    if (!Array.isArray(stages) || stages.length !== 2 || stages[0]?.stage_id !== 'start' || stages[1]?.stage_id !== 'finish'
      || stages[1].min_count !== 1 || !number(stages[0].min_count) || !stages.every(stage => Object.keys(stage).length === 3 && predicate(stage.where))
      || 'where' in spec || 'threshold' in spec || 'distinct_field' in spec) return
  } else if ('stages' in spec || !number(spec.threshold) || !predicate(spec.where)
    || (spec.type === 'distinct' ? !distinct.includes(spec.distinct_field ?? '') : 'distinct_field' in spec)) return
  if (!hasDuplicateFields(raw, spec)) return spec
}
