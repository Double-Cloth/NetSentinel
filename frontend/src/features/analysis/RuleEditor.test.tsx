import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { DraftForm } from './RuleEditor'
import { RulesPanel } from './RulesPanel'
import { examples, readFormSpec, changeDetection } from './ruleForm'
import { draftTemplate } from './ruleSpec'
import { describeRule } from './explainFinding'

afterEach(() => vi.restoreAllMocks())

const props = { session: { user: { id: 'test', username: 'admin', role: 'admin' as const },
  permissions: ['rules.validate', 'rules.draft', 'rules.publish'], csrf_token: '' }, search: '', go: vi.fn(), onNavigate: vi.fn() }

it.each(examples)('快捷示例 $label 可往返表单，包含用途与触发条件', ({ spec, hint }) => {
  expect(readFormSpec(JSON.stringify(spec))).toEqual(spec)
  expect(hint).toContain('分钟内')
  expect(describeRule(spec)).toContain('时告警')
  const html = renderToStaticMarkup(<DraftForm {...props} initial={{ rule_id: 'A', draft_revision: 1, row_version: 0, spec }} />)
  expect(html).toContain('编辑 JSON')
  expect(html).toContain('已保存的规则 ID 固定')
  expect(html.includes('完成条件')).toBe(spec.type === 'sequence')
  expect(html.includes('去重字段')).toBe(spec.type === 'distinct')
  expect(html).toContain('发布修订 1')
})

it('切换来源和检测方式清除不适用的字段，保留身份、窗口与阈值', () => {
  const start = { ...draftTemplate('distinct'), rule_id: 'a', name: '测试', group_by: ['user.name'] }
  const sequence = changeDetection(start, 'nginx', 'sequence')
  expect(sequence).toMatchObject({ rule_id: 'a', name: '测试', group_by: ['source_host', 'src_ip'],
    window_seconds: 300, stages: [{ min_count: 3, where: { value: 404 } }, { min_count: 1, where: { value: 200 } }] })
  expect(sequence).not.toHaveProperty('distinct_field')
  expect(sequence).not.toHaveProperty('threshold')
  const count = changeDetection(sequence, 'nginx', 'count')
  expect(count).not.toHaveProperty('stages')
  expect(count.threshold).toBe(3)
  expect(changeDetection(count, 'nginx', 'distinct').distinct_field).toBe('http.path')
})

it('单层全部和任意条件可以编辑，复杂规则、损坏结构和超大整数保留原文入口', () => {
  const base = draftTemplate('count')
  const raw = (where: unknown) => JSON.stringify({ ...base, where })
  for (const key of ['all', 'any']) {
    const group = { [key]: [base.where, { field: 'ssh.invalid_user', op: 'eq', value: true }] }
    expect(readFormSpec(raw(group))?.where).toEqual(group)
    expect(readFormSpec(raw({ all: [group] }))).toBeUndefined()
  }
  for (const bad of ['{', 'null', JSON.stringify({ ...base, unknown: true }), raw(null), raw({ all: [null] }), raw({ field: 'kind', op: 'in', value: ['ssh.auth_failed'] }),
    JSON.stringify({ ...draftTemplate('sequence'), stages: [null, null] })]) expect(readFormSpec(bad)).toBeUndefined()
  const large = JSON.stringify(examples[4].spec).replace('http.status', 'http.bytes_sent').replace('500', '9223372036854775807')
  expect(readFormSpec(large)).toBeUndefined()
  const html = renderToStaticMarkup(<DraftForm {...props} initial={{ rule_id: 'A', draft_revision: 1, row_version: 0,
    spec: { ...base, where: { any: [{ all: [base.where] }] } } }} />)
  expect(html).toContain('id="rule-json"')
  expect(html).toContain('any')
})

it('仅管理员可创建草稿，分析员可校验，审计者不显示弹窗入口', () => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: undefined, loading: false, reload: vi.fn(), error: undefined })
  const admin = renderToStaticMarkup(<RulesPanel {...props} />)
  expect(admin).toContain('新建草稿')
  expect(admin).toContain('aria-haspopup="dialog"')
  expect(admin).not.toContain('id="rule-form"')
  const analyst = { ...props.session, permissions: ['rules.validate'], user: { ...props.session.user, role: 'analyst' as const } }
  expect(renderToStaticMarkup(<RulesPanel {...props} session={analyst} />)).toContain('校验并试跑')
  expect(renderToStaticMarkup(<DraftForm {...props} session={analyst} />)).not.toContain('保存草稿')
  const auditor = { ...analyst, permissions: [], user: { ...analyst.user, role: 'auditor' as const } }
  expect(renderToStaticMarkup(<RulesPanel {...props} session={auditor} />)).not.toMatch(/校验并试跑|新建草稿/)
})
