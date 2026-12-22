import { expect, it } from 'vitest'
import { retainPageSelection } from './pageSelection'

it('移出当前页的选择不会在记录返回时复活', () => {
  const initial = ['A', 'B']
  const refreshed = retainPageSelection(initial, ['B', 'C'])
  expect(refreshed).toEqual(['B'])
  expect(retainPageSelection(refreshed, ['A', 'B'])).toEqual(['B'])
  expect(retainPageSelection(refreshed, [])).toEqual([])
  expect(retainPageSelection([], ['A', 'B'])).toEqual([])
  expect(initial).toEqual(['A', 'B'])
})

it('同页记录更新、顺序变化与新增记录均保留现有选择', () => {
  const selected = ['A', 'B']
  expect(retainPageSelection(selected, ['B', 'C', 'A'])).toBe(selected)
  expect(retainPageSelection(selected, ['A', 'B'])).toBe(selected)
})
