import { describe, expect, it } from 'vitest'
import { describeRule, explainFinding, matchedSpec } from './explainFinding'
import { draftTemplate } from './ruleSpec'
import type { Finding } from './types'

const finding = {
  rule_id: 'custom', rule_version: 2, spec_hash: 'hash', window_start_us: 0, window_end_us: 300_000_000,
  threshold: 5, actual_count: 7, detection_type: 'count',
} as Finding

describe('告警解释', () => {
  it('只采用与历史告警匹配的规则，不把相同编号的修订当作原始条件', () => {
    const spec = { ...draftTemplate('count'), rule_id: 'custom' }
    const snapshot = { version: 2, spec_hash: 'hash', spec, engine_semantics_version: '1' }
    expect(matchedSpec(finding, snapshot)).toBe(spec)
    expect(matchedSpec(finding, { ...snapshot, version: 3 })).toBeUndefined()
    expect(matchedSpec(finding, { ...snapshot, spec_hash: 'changed' })).toBeUndefined()
    expect(explainFinding(finding).reason).toContain('7 次')
    expect(explainFinding(finding).impact).not.toContain('密码')
  })

  it('区分无效账户与一般登录失败', () => {
    const spec = draftTemplate('count')
    expect(explainFinding(finding, spec).impact).toContain('输错')
    const { reason, impact } = explainFinding(finding, { ...spec, where: { all: [
      spec.where, { field: 'ssh.invalid_user', op: 'eq', value: true },
    ] } })
    expect(reason).toContain('5 分钟内，')
    expect(reason).toContain('使用无效账户')
    expect(impact).toContain('试探')
  })

  it('区分事件数量和不同账户数', () => {
    const result = explainFinding({ ...finding, detection_type: 'distinct', actual_distinct: 5, distinct_field: 'user.name' }, draftTemplate('distinct'))
    expect(result.reason).toContain('7 次「SSH 登录失败」涉及 5 个不同的账户')
    expect(result.impact).toContain('多个账户')
  })

  it('分别解释开始和完成阶段，不能把可选分支当作成功登录', () => {
    const sequence = { ...finding, detection_type: 'sequence' as const, stage_counts: { start: 7, finish: 1 } }
    const spec = draftTemplate('sequence')
    const result = explainFinding(sequence, spec)
    expect(result.reason).toContain('7 次「SSH 登录失败」（至少 5 次），随后发生 1 次「SSH 登录成功」')
    expect(result.impact).toContain('如果这次登录未经授权')
    const finish = spec.stages![1]
    finish.where = { any: [finish.where, { field: 'src_ip', op: 'eq', value: '192.0.2.1' }] }
    expect(explainFinding(sequence, spec).impact).not.toContain('登录成功')
  })

  it('解释自定义网站请求条件', () => {
    const { reason, impact } = explainFinding(finding, { ...draftTemplate('count'), source: 'nginx',
      where: { field: 'http.status', op: 'gte', value: 500 } })
    expect(reason).toContain('响应状态码至少为「500」')
    expect(impact).toContain('网站')
  })
})

it('用主机、来源和阈值解释已发布的规则', () => {
  expect(describeRule(draftTemplate('count'))).toContain('5 分钟内，「SSH 登录失败」达到 5 次')
  expect(describeRule(draftTemplate('distinct'))).toContain('3 个不同的账户')
  expect(describeRule(draftTemplate('sequence'))).toContain('随后出现「SSH 登录成功」')
})
