import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { UsersPanel } from './UsersPanel'

afterEach(() => vi.restoreAllMocks())

function render(permissions: string[]) {
  const session = { user: { id: 'fixture', username: 'reviewer', role: 'analyst' as const }, permissions, csrf_token: '' }
  return renderToStaticMarkup(<UsersPanel session={session} search="" go={vi.fn()} onNavigate={vi.fn()} onSwitch={vi.fn()} />)
}

it('个人页根据实际权限展示入口，查询本人审计，不请求用户列表', () => {
  const query = vi.spyOn(business, 'useAPI').mockReturnValue({ loading: true, reload: vi.fn(), data: undefined, error: undefined })
  const html = render(['alerts.read', 'alerts.claim', 'tasks.read', 'audit.read'])
  expect(query.mock.calls.map(([path]) => path)).toEqual(['/audit-logs?actor_id=fixture&limit=6'])
  expect(html).toContain('切换账号')
  expect(html).toContain('可操作')
  expect(html).toContain('只读')
  expect(html).toContain('href="/audit?actor_id=fixture"')
  expect(html).not.toContain('href="/rules"')
  expect(html).not.toContain('新建用户')
  query.mockClear()
  expect(render(['alerts.read'])).not.toContain('最近操作')
  expect(query).not.toHaveBeenCalled()
})
