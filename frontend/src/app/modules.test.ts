import { expect, it } from 'vitest'
import { detailReturn } from './modules'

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
