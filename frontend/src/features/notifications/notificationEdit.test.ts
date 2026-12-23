import { expect, it } from 'vitest'
import { reconcileNotificationEdit } from './notificationEdit'

const previous = { enabled: true, severities: ['high', 'critical'], detection_types: ['count'] }
const latest = { enabled: false, severities: ['medium'], detection_types: ['sequence'] }

it('保留本地级别修改，未编辑的启停和类型采用最新服务器值', () => {
  expect(reconcileNotificationEdit(previous, latest, { ...previous, severities: ['low'] }))
    .toEqual({ enabled: false, severities: ['low'], detection_types: ['sequence'] })
})

it('同字段同时变更时保留本地选择供核对，后续恢复以新基线合并', () => {
  const input = { enabled: false, severities: ['critical'], detection_types: ['distinct'] }
  const first = reconcileNotificationEdit(previous, latest, input)
  expect(first).toEqual(input)
  expect(reconcileNotificationEdit(latest, previous, first))
    .toEqual({ enabled: true, severities: ['critical'], detection_types: ['distinct'] })
})

it('选择仅换序视为未编辑，数组不与原对象共享引用', () => {
  const result = reconcileNotificationEdit(previous, latest, { ...previous, severities: ['critical', 'high'] })
  expect(result).toEqual(latest)
  result.severities.push('low')
  expect(latest.severities).toEqual(['medium'])
})

it('合并结果不携带凭据或删除密钥意图', () => {
  const input = { ...previous, webhook: 'synthetic', secret: 'synthetic', clear_secret: true }
  expect(Object.keys(reconcileNotificationEdit(previous, latest, input)).sort())
    .toEqual(['detection_types', 'enabled', 'severities'])
})
