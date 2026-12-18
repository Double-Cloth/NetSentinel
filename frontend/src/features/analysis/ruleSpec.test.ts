import { decodeExactJSON } from '../../shared/api/client'
import { describe, expect, it } from 'vitest'
import { draftTemplate, ruleDifferences } from './ruleSpec'

describe('规则版本对比', () => {
  it('显示分组、谓词、窗口、阈值、严重性的独立变化', () => {
    const base = draftTemplate('count')
    const next = { ...base, group_by: ['src_ip'], where: { field: 'kind', op: 'eq', value: 'ssh.auth_success' },
      window_seconds: 60, threshold: 2, severity: 'high' }
    expect(ruleDifferences(base, next).map(change => change.label)).toEqual(['分组', '窗口（秒）', '严重性', '谓词', '阈值'])
  })
  it('字段顺序相同语义的谓词不产生差异，保留分组顺序', () => {
    const base = draftTemplate('count')
    const next = { ...base, where: { value: 'ssh.auth_failed', op: 'eq', field: 'kind' }, group_by: [...base.group_by].reverse() }
    expect(ruleDifferences(base, next).map(change => change.label)).toEqual(['分组'])
  })
  it('识别类型切换、去重字段和两阶段谓词及阈值', () => {
    const changes = ruleDifferences(draftTemplate('distinct'), draftTemplate('sequence'))
    expect(changes.map(change => change.label)).toEqual(['类型', '谓词', '阈值', '去重字段', '开始阶段谓词', '开始阶段阈值', '完成阶段谓词', '完成阶段阈值'])
    expect(changes.find(change => change.label === '开始阶段阈值')).toMatchObject({ before: '（未设置）', after: '3' })
  })
  it('版本重载和差异保留 int64 谓词边界的每一位', () => {
    const base = draftTemplate('count')
    const previous = decodeExactJSON('{"field":"http.bytes_sent","op":"in","value":[-9223372036854775808,9223372036854775806]}')
    const current = decodeExactJSON('{"field":"http.bytes_sent","op":"in","value":[-9223372036854775808,9223372036854775807]}')
    expect(JSON.stringify(previous)).toContain('-9223372036854775808,9223372036854775806')
    const diff = ruleDifferences({ ...base, where: previous }, { ...base, where: current })
    expect(diff).toHaveLength(1)
    expect(diff[0].before).toContain('9223372036854775806')
    expect(diff[0].after).toContain('9223372036854775807')
  })
})
