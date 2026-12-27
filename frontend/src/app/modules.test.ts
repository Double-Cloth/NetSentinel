import { expect, it } from 'vitest'
import { detailReturn, matchRoute, navigationGroups, settingsLinks } from './modules'

it('导航优先展示工作台和告警，再分组展示采集分析与系统管理', () => {
  expect(navigationGroups.map(group => group.items.map(item => item.path))).toEqual([
    ['/', '/alerts', '/me'], ['/tasks', '/rules'], ['/sources', '/datasets'], ['/audit', '/settings'],
  ])
  expect(matchRoute('/alerts/A1').page?.path).toBe('/alerts')
})

it('我的告警可返回原状态和页码，不接受 URL 指定负责人、未认领或重复条件', () => {
  const href = '/me?status=acknowledged&severity=high&offset=25'
  expect(matchRoute(href)).toMatchObject({ title: '我的', kind: '/me', valid: true })
  expect(detailReturn('/alerts', null, new URLSearchParams({ back: href }).toString())).toEqual({ href, label: '我的告警' })
  for (const back of ['/me?assignee_id=other', '/me?status=open', '/me?status=closed&status=false_positive']) {
    expect(matchRoute(back).valid).toBe(false)
    expect(detailReturn('/alerts', null, new URLSearchParams({ back }).toString()).href).toBe('/alerts')
  }
})

it('审计深链接独立高亮，保留原筛选条件', () => {
  expect(matchRoute('/audit?action=auth.login&offset=25')).toMatchObject({
    page: { path: '/audit' }, tab: undefined, kind: '/audit', valid: true, search: 'action=auth.login&offset=25',
  })
  expect(matchRoute('/audit?offset=1&offset=2').valid).toBe(false)
})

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

it('日志源主机独立于系统设置，旧链接仍保留分页及执行记录', () => {
  expect(settingsLinks.map(item => item.path)).toEqual(['/settings', '/settings/notifications', '/settings/logs'])
  expect(matchRoute('/settings/logs')).toMatchObject({ page: { path: '/settings' }, title: '日志数据管理', valid: true })
  expect(matchRoute('/settings/logs?source=ssh').valid).toBe(false)
  for (const path of ['/sources', '/settings/sources']) {
    const list = path + '?offset=25'
    expect(matchRoute(list)).toMatchObject({ kind: '/sources', page: { path: '/sources' }, tab: undefined, valid: true })
    expect(matchRoute(path + '/S1?attempt=A1')).toMatchObject({ id: 'S1', kind: 'source', page: { path: '/sources' }, valid: true })
    expect(detailReturn('/sources', list, '')).toEqual({ href: list, label: '日志源列表' })
    expect(matchRoute(path + '?offset=1&offset=2').valid).toBe(false)
  }
})

it.each([
  '/sources?format=ssh_rfc3339&health=failed&q=lab&order=attention',
  '/sources/S1?kind=retry&status=failed&from_us=0',
  '/rules?q=R-001&draft_q=R&severity=high&deleted=true',
  '/tasks?q=demo&origin=manual&from_us=0',
  '/datasets?q=node&status=ready&origin=automatic&to_us=100000',
  '/settings?role=analyst&status=pending&q=user',
])('列表新条件可回填并拒绝重复项 %s', url => {
  expect(matchRoute(url).valid).toBe(true)
  expect(matchRoute(url + '&' + url.split('?')[1]).valid).toBe(false)
})
