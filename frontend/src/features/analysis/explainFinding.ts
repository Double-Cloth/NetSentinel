import type { Finding, PublishedRule, RuleSpec } from './types'

const fields: Record<string, string> = {
  source_host: '日志主机', src_ip: '来源 IP', 'user.name': '账户', kind: '事件类型',
  'ssh.invalid_user': '无效账户', 'ssh.auth_method': '认证方式', 'http.method': '请求方法',
  'http.path': '请求路径', 'http.status': '响应状态码', 'http.bytes_sent': '发送字节数',
}
const kinds: Record<string, string> = {
  'ssh.auth_failed': 'SSH 登录失败', 'ssh.auth_success': 'SSH 登录成功', 'http.access': '网站访问',
}
const operators: Record<string, string> = {
  eq: '为', neq: '不为', gt: '大于', gte: '至少为', lt: '小于', lte: '至多为', prefix: '开头为', regex: '匹配正则表达式',
}

export const fieldName = (field: string) => fields[field] ?? field
export function displayValue(field: string, value: unknown) {
  if (typeof value === 'boolean') return value ? '是' : '否'
  if (typeof value !== 'string') return JSON.stringify(value)
  return field === 'kind' && Object.hasOwn(kinds, value) ? kinds[value] : value
}

export function matchedSpec(f: Finding, snapshot?: PublishedRule['snapshot']) {
  if (snapshot && snapshot.version === f.rule_version && snapshot.spec_hash === f.spec_hash &&
    snapshot.spec.rule_id === f.rule_id && snapshot.spec.type === f.detection_type) return snapshot.spec
}

type Predicate = { all?: Predicate[]; any?: Predicate[]; field?: string; op?: string; value?: unknown }

export function condition(node: Predicate): string {
  const parts = node.all ?? node.any
  if (parts) return parts.length === 1 ? condition(parts[0]) : '（' + parts.map(condition).join(node.all ? ' 且 ' : ' 或 ') + '）'
  const { field = '', op = '', value } = node
  if (op === 'exists') return fieldName(field) + (value ? '有记录' : '未记录')
  if ((op === 'in' || op === 'not_in') && Array.isArray(value)) {
    return fieldName(field) + (op === 'in' ? '属于' : '不属于') + value.map(item => '「' + displayValue(field, item) + '」').join('、')
  }
  if (field === 'kind' && op === 'eq') return displayValue(field, value)
  if (field === 'ssh.invalid_user' && op === 'eq' && value === true) return '使用无效账户'
  return fieldName(field) + (operators[op] ?? op) + '「' + displayValue(op === 'neq' ? field : '', value) + '」'
}

// 只用每次命中都必须满足的条件判断影响，不能从“或”的某一分支推断登录成功。
function requires(node: Predicate | undefined, field: string, value: unknown): boolean {
  if (node?.all) return node.all.some(child => requires(child, field, value))
  return node?.field === field && node.op === 'eq' && node.value === value
}

export function explainFinding(f: Finding, spec?: RuleSpec) {
  const micros = (value: number) => BigInt(JSON.stringify(value))
  const seconds = Number(micros(f.window_end_us) - micros(f.window_start_us)) / 1_000_000
  const period = seconds % 60 === 0 ? seconds / 60 + ' 分钟内' : seconds + ' 秒内'
  const start = (spec?.stages?.[0]?.where ?? spec?.where) as Predicate | undefined
  const finish = spec?.stages?.[1]?.where as Predicate | undefined
  const event = start ? condition(start) : '符合条件的事件'
  let reason = `${period}，${event}共 ${f.actual_count} 次，达到 ${f.threshold} 次的触发门槛。`
  if (f.detection_type === 'distinct') {
    reason = `${period}，${f.actual_count} 次「${event}」涉及 ${f.actual_distinct} 个不同的${fieldName(f.distinct_field!)}，规则设定的门槛为 ${f.threshold} 个。`
  } else if (f.detection_type === 'sequence') {
    reason = `${period}，先发生 ${f.stage_counts?.start ?? f.actual_count} 次「${start ? event : '开始事件'}」（至少 ${f.threshold} 次），随后发生 ${f.stage_counts?.finish ?? 1} 次「${finish ? condition(finish) : '完成事件'}」。`
  }

  let impact = '这些活动符合告警条件。请对照原文核实是否为预期操作，目前无法确定受影响的范围。'
  if (spec?.source === 'nginx') {
    impact = '如果这些请求来自异常程序，可能占用网站资源，让正常用户访问变慢。请核对请求路径和响应状态码。'
  } else if (requires(finish ?? start, 'kind', 'ssh.auth_success')) {
    impact = '已有登录成功的记录。如果这次登录未经授权，登录者可能读取该账户的文件或执行命令。请尽快向账户持有人核实。'
  } else if (!finish && requires(start, 'kind', 'ssh.auth_failed')) {
    if (requires(start, 'ssh.invalid_user', true)) {
      impact = '有人可能在试探哪些账户存在，以便继续猜测密码。这些失败记录不能证明有人登录成功。'
    } else if (f.distinct_field === 'user.name' && (f.actual_distinct ?? 0) > 1) {
      impact = '有人可能在多个账户上尝试密码，弱密码账户有被冒用的风险。请核对这些账户随后是否有异常登录。'
    } else {
      impact = '可能有人在猜测密码，也可能是本人输错了密码或程序仍在使用旧凭据。若密码被猜中，账户可能被冒用。请核对后续登录记录。'
    }
  }
  return { reason, impact }
}

// 仅解释服务端已校验的版本，编辑中的不完整输入不作推断。
export function describeRule(spec: RuleSpec) {
  const period = spec.window_seconds % 60 ? spec.window_seconds + ' 秒' : spec.window_seconds / 60 + ' 分钟'
  const scope = '按' + spec.group_by.map(fieldName).join('、') + '分组。' + period + '内，'
  if (spec.type === 'sequence' && spec.stages) {
    const [start, finish] = spec.stages
    return scope + '先出现至少 ' + start.min_count + ' 次「' + condition(start.where as Predicate) + '」，随后出现「' + condition(finish.where as Predicate) + '」时告警。'
  }
  const event = condition(spec.where as Predicate)
  if (spec.type === 'distinct') return scope + '「' + event + '」涉及至少 ' + spec.threshold + ' 个不同的' + fieldName(spec.distinct_field!) + '时告警。'
  return scope + '「' + event + '」达到 ' + spec.threshold + ' 次时告警。'
}
