import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { SourceDetail, SourcesPanel } from './SourcesPanel'

afterEach(() => { vi.restoreAllMocks() })

const source = { id: 'S1', name: 'test-host', format: 'ssh_rfc3339', health: 'pending', enabled: false,
  last_success_at_us: null, next_collection_at_us: null, next_offset: 0, next_line: 1, interval_seconds: 60 }
const page = { items: [source], limit: 25, offset: 0, has_more: false }
const props = { session: { user: { id: 'fixture', username: 'manager', role: 'admin' as const },
  permissions: ['sources.manage', 'sources.test', 'sources.retry', 'sources.delete'], csrf_token: '' }, search: '', go: vi.fn(), onNavigate: vi.fn() }

it('管理员可在列表直接增删，审计员只能查看主机', () => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: page, loading: false, reload: vi.fn(), error: undefined })
  const admin = renderToStaticMarkup(<SourcesPanel {...props} />)
  const reader = renderToStaticMarkup(<SourcesPanel {...props} session={{ ...props.session,
    user: { ...props.session.user, role: 'auditor' }, permissions: [] }} />)
  for (const label of ['添加主机', '删除主机 test-host']) {
    expect(admin).toContain(label)
    expect(reader).not.toContain(label)
  }
  expect(reader).toContain('href="/sources/S1"')
})

it.each([undefined, 'g1'])('仅在尚无采集断点时提示历史告警风险，代次为 %s', generation => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/log-sources/S1' ? { ...source, health: 'disabled', generation }
      : path === '/log-sources/options' ? undefined : { ...page, items: [] },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<SourceDetail {...props} id="S1" />)
  expect(html.includes('历史记录也可能触发告警')).toBe(!generation)
  expect(html.includes('aria-describedby="source-first-read"')).toBe(!generation)
})

it('已删除主机的历史链接不再提供管理操作', () => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/log-sources/S1' ? { ...source, health: 'deleted' } : { ...page, items: [] },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<SourceDetail {...props} id="S1" />)
  expect(html).toContain('主机已删除')
  expect(html).toContain('查看此来源的采集批次')
  expect(html).not.toMatch(/编辑采集设置|测试连接与预览|重试采集/)
})
