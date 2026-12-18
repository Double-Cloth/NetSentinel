import { expect, it } from 'vitest'
import { detailReturn, matchRoute } from './modules'

it('列表上下文只在所属模块内沿用', () => {
  expect(detailReturn('/tasks', '/tasks?status=failed&offset=25', '').href).toBe('/tasks?status=failed&offset=25')
  expect(detailReturn('/rules', '/tasks?status=failed', '').href).toBe('/rules')
  expect(detailReturn('/datasets', '/alerts/A1?back=%2F', '')).toEqual({ href: '/alerts/A1?back=%2F', label: '告警详情' })
})

it('告警详情可回到工作台、投递记录或原筛选', () => {
  for (const href of ['/?from_us=123', '/settings/notifications?status=dead', '/alerts?rule_id=R-001&offset=50']) {
    expect(detailReturn('/alerts', null, new URLSearchParams({ back: href }).toString()).href).toBe(href)
  }
})

it.each(['//example.org', '/alerts/other', '/settings/users', 'https://example.org', '/#main'])('忽略无效的返回地址 %s', href => {
  expect(detailReturn('/alerts', null, new URLSearchParams({ back: href }).toString()).href).toBe('/alerts')
})

it.each(['//example.org', '/alerts?a=1', '/alerts?offset=-1', '/alerts?limit=200', '/alerts?rule_id=x&rule_id=y', '/alerts?status=%ZZ'])('拒绝异常的返回条件 %s', back => {
  expect(detailReturn('/alerts', null, new URLSearchParams({ back }).toString()).href).toBe('/alerts')
})

it('详情、设置别名、保留字和非法路径使用同一套页面匹配', () => {
  expect(matchRoute('/rules/sandbox/edit')).toMatchObject({ kind: 'edit', id: 'sandbox', title: '编辑规则' })
  expect(matchRoute('/settings/users').title).toBe('账号与权限')
  expect(matchRoute('/settings/sources/S1?attempt=A1').page?.path).toBe('/settings')
  expect(matchRoute('/tasks/%2F').page).toBeUndefined()
  expect(matchRoute('/datasets/D1?view=lines&line=1').valid).toBe(true)
  expect(matchRoute('/datasets/D1?line=1&line=2').valid).toBe(false)
  expect(detailReturn('/rules', '/alerts/A1?offset=25', '').label).toBe('告警详情')
})

it('无效视图不能改变当前数据范围', () => {
  expect(matchRoute('/alerts?status=active&view=summary').valid).toBe(true)
  expect(matchRoute('/alerts?view=full').valid).toBe(false)
  expect(matchRoute('/rules?draft_offset=25&source=ssh').valid).toBe(true)
  expect(matchRoute('/rules?draft_offset=1000001').valid).toBe(false)
})
