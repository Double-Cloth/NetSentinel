import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { RecentSources } from '../overview/RecentSources'
import { SourceDetail, SourcesPanel } from './SourcesPanel'
import { watchSuccessAge } from './SuccessAge'

afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers(); vi.unstubAllGlobals() })

const source = { id: 'S1', name: 'test-host', format: 'ssh_rfc3339', health: 'pending', enabled: false,
  last_success_at_us: null, next_collection_at_us: null, next_offset: 0, next_line: 1, interval_seconds: 60 }
const page = { items: [source], limit: 25, offset: 0, has_more: false }
const props = { session: { user: { id: 'fixture', username: 'manager', role: 'admin' as const },
  permissions: ['sources.manage', 'sources.test', 'sources.retry', 'sources.delete'], csrf_token: '' }, search: '', go: vi.fn(), onNavigate: vi.fn() }

it('成功时间按服务端秒边界更新，隐藏暂停，恢复追平，销毁后停止', () => {
  vi.useFakeTimers()
  const tab = Object.assign(new EventTarget(), { hidden: false })
  vi.stubGlobal('window', globalThis)
  vi.stubGlobal('document', tab)
  const seconds: number[] = []
  const stop = watchSuccessAge(9_750_000, value => seconds.push(value))
  vi.advanceTimersByTime(249)
  expect(seconds).toEqual([9])
  vi.advanceTimersByTime(1001)
  expect(seconds).toEqual([9, 10, 11])
  tab.hidden = true
  tab.dispatchEvent(new Event('visibilitychange'))
  vi.advanceTimersByTime(4000)
  tab.hidden = false
  tab.dispatchEvent(new Event('visibilitychange'))
  expect(seconds).toEqual([9, 10, 11, 15])
  stop()
  tab.dispatchEvent(new Event('visibilitychange'))
  vi.advanceTimersByTime(2000)
  expect(seconds).toEqual([9, 10, 11, 15])
})

it.each([null, 0, 9_750_000])('工作台仅在来源提供成功时长时计时，年龄 %s', age => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: { ...page, items: [{ ...source, last_success_age_us: age }] },
    loading: false, reload: vi.fn(), error: undefined })
  const html = renderToStaticMarkup(<RecentSources {...props} />)
  if (age === null) expect(html).not.toContain('秒前成功')
  else expect(html).toContain(Math.floor(age / 1e6) + ' 秒前成功')
})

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
