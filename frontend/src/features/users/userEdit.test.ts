import { expect, it } from 'vitest'
import { reconcileUserEdit } from './userEdit'

it('保留本地角色修改并采用另一管理员停用的最新状态', () => {
  expect(reconcileUserEdit(
    { role: 'analyst', enabled: true },
    { role: 'analyst', enabled: false },
    { role: 'auditor', enabled: true },
  )).toEqual({ role: 'auditor', enabled: false })
})

it('保留本地启停修改并采用服务器的新角色', () => {
  expect(reconcileUserEdit(
    { role: 'analyst', enabled: true },
    { role: 'auditor', enabled: true },
    { role: 'analyst', enabled: false },
  )).toEqual({ role: 'auditor', enabled: false })
})

it('本地与服务器修改同一字段时保留明确输入供用户核对', () => {
  expect(reconcileUserEdit(
    { role: 'analyst', enabled: true },
    { role: 'admin', enabled: false },
    { role: 'auditor', enabled: true },
  )).toEqual({ role: 'auditor', enabled: false })
})

it('没有本地修改时完全采用最新状态，后续冲突按新的基线合并', () => {
  const previous = { role: 'analyst', enabled: true } as const
  const latest = { role: 'auditor', enabled: false } as const
  expect(reconcileUserEdit(previous, latest, previous)).toEqual(latest)
  expect(reconcileUserEdit(latest, { role: 'admin', enabled: false }, { role: 'auditor', enabled: true }))
    .toEqual({ role: 'admin', enabled: true })
})
