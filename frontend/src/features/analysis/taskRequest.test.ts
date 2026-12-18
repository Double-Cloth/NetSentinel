import { describe, expect, it } from 'vitest'
import type { Dataset } from '../datasets/types'
import { buildTaskRequest, type RuleSelection } from './taskRequest'

const dataset = { id: 'input-a', format: 'ssh_rfc3339', status: 'ready', valid_lines: 5 } as Dataset
const selected = (rule_id: string, version = 1, source = 'ssh'): RuleSelection => ({ rule_id, version, source, name: rule_id })

describe('手动任务的规则选择', () => {
  it('默认模式省略规则数组，让服务端在创建时匹配当前启用版本', () => {
    expect(buildTaskRequest(dataset, 'default', [selected('old', 2)])).toEqual({ dataset_id: 'input-a' })
  })

  it('显式版本按规则 ID 排序，同一集合不同排列得到相同请求正文', () => {
    const one = [selected('R-003', 1), selected('R-001', 2)]
    const body = buildTaskRequest(dataset, 'explicit', one)
    expect(body).toEqual({ dataset_id: 'input-a', rules: [{ rule_id: 'R-001', version: 2 }, { rule_id: 'R-003', version: 1 }] })
    expect(JSON.stringify(body)).toBe(JSON.stringify(buildTaskRequest(dataset, 'explicit', [...one].reverse())))
    expect(one[0].rule_id).toBe('R-003')
    expect(buildTaskRequest(dataset, 'explicit', [selected('R-001', 1)])).not.toEqual(buildTaskRequest(dataset, 'explicit', [selected('R-001', 2)]))
  })

  it('拒绝空选择、同一规则的两个版本和来源不匹配', () => {
    expect(() => buildTaskRequest(dataset, 'explicit', [])).toThrow('1—100')
    expect(() => buildTaskRequest(dataset, 'explicit', [selected('R-001'), selected('R-001', 2)])).toThrow('一个版本')
    expect(() => buildTaskRequest(dataset, 'explicit', [selected('R-002', 1, 'nginx')])).toThrow('不兼容')
    expect(buildTaskRequest({ ...dataset, format: 'nginx_combined' }, 'explicit', [selected('R-002', 1, 'nginx')])).toHaveProperty('rules')
  })

  it('允许历史发布版，拒绝草稿或非整数版本，遵守一百条规则上限', () => {
    for (const version of [0, -1, 1.2, NaN, Number.MAX_SAFE_INTEGER + 1]) {
      expect(() => buildTaskRequest(dataset, 'explicit', [selected('R-001', version)])).toThrow('不兼容')
    }
    const hundred = Array.from({ length: 100 }, (_, index) => selected(`RULE-${index}`))
    expect(buildTaskRequest(dataset, 'explicit', hundred).rules).toHaveLength(100)
    expect(() => buildTaskRequest(dataset, 'explicit', [...hundred, selected('overflow')])).toThrow('1—100')
  })

  it('禁止以已删除、失败或空数据集创建任务', () => {
    for (const invalid of [{ ...dataset, deleted: true }, { ...dataset, status: 'failed' as const }, { ...dataset, valid_lines: 0 }]) {
      expect(() => buildTaskRequest(invalid, 'default', [])).toThrow('就绪数据集')
    }
  })
})
