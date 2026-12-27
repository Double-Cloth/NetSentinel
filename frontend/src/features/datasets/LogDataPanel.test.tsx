import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { LogDataPanel } from './LogDataPanel'

afterEach(() => vi.restoreAllMocks())

it.each([0, 2])('没有数据集和采集记录，剩余 %i 个任务时正确显示清除入口', tasks => {
  vi.spyOn(business, 'useAPI').mockReturnValue({
    data: { tasks, datasets: 0, lines: 0, attempts: 0, sandboxes: 0, alerts: 0, investigations: 0, conversations: 0, actions: 0, deliveries: 0, revision: 'fixture' },
    loading: false, error: undefined, reload: vi.fn(),
  })
  const html = renderToStaticMarkup(<LogDataPanel session={{
    user: { id: 'admin', username: 'admin', role: 'admin' }, permissions: ['datasets.purge'], csrf_token: 'synthetic',
  }} />)
  expect(html.includes('当前没有可清除的日志数据')).toBe(tasks === 0)
  expect(html.includes('清除全部日志')).toBe(tasks > 0)
})
