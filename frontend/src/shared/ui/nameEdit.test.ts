import { expect, it } from 'vitest'
import { reconcileNameEdit } from './nameEdit'

it('保留本地名称并以最新服务器名称及版本作为基线', () => {
  const initial = { name: '本地输入', original: '', version: 0 }
  const latest = { id: 'A', display_name: '其他会话', row_version: 1 }
  const result = reconcileNameEdit(initial, latest, 'A')
  expect(result).toEqual({ name: '本地输入', original: '其他会话', version: 1 })
  expect(reconcileNameEdit(result!, { ...latest, display_name: '再次修改', row_version: 2 }, 'A'))
    .toEqual({ name: '本地输入', original: '再次修改', version: 2 })
  expect(initial).toEqual({ name: '本地输入', original: '', version: 0 })
})

it('未编辑名称采用服务器当前值，主动清空名称仍保留', () => {
  const latest = { id: 'A', display_name: '新名称', row_version: 3 }
  expect(reconcileNameEdit({ name: '旧名称', original: '旧名称', version: 2 }, latest, 'A'))
    .toEqual({ name: '新名称', original: '新名称', version: 3 })
  expect(reconcileNameEdit({ name: '', original: '旧名称', version: 2 }, latest, 'A'))
    .toEqual({ name: '', original: '新名称', version: 3 })
  expect(reconcileNameEdit({ name: '本地名称', original: '旧名称', version: 2 }, { id: 'A', row_version: 3 }, 'A'))
    .toEqual({ name: '本地名称', original: '', version: 3 })
})

it('删除、错误标识及无效版本不得成为重新提交的依据', () => {
  const draft = { name: '本地名称', original: '', version: 0 }
  for (const latest of [
    { id: 'A', deleted: true, row_version: 1 }, { id: 'B', row_version: 1 },
    { id: 'A' }, { id: 'A', row_version: -1 }, { id: 'A', row_version: 1.5 },
  ]) expect(reconcileNameEdit(draft, latest, 'A')).toBeUndefined()
})
