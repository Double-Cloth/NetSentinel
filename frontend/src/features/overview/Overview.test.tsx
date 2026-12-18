import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { Overview } from './Overview'

afterEach(() => { vi.restoreAllMocks() })

it.each([
  ['admin', ['sources.manage', 'users.manage'], '采集失败', '待审账号'],
  ['analyst', ['alerts.claim', 'alerts.act'], '待认领', '我负责的'],
  ['auditor', ['audit.read', 'notifications.read'], '审计记录', '投递记录'],
] as const)('工作台按 %s 的实际权限排列常用入口', (role, permissions, first, second) => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: undefined, loading: true, error: undefined, reload: vi.fn() })
  const render = (allowed: string[]) => renderToStaticMarkup(<Overview search="" go={vi.fn()} onNavigate={vi.fn()}
    session={{ user: { id: 'fixture', username: role, role }, permissions: allowed, csrf_token: '' }} />)
    .split('aria-label="常用操作"')[1].split('</nav>')[0]
  const html = render([...permissions])
  expect(html).toContain(first)
  expect(html.indexOf(second)).toBeGreaterThan(html.indexOf(first))
  expect(render([])).not.toContain('href=')
})

function renderSummary(alerts: number, search = '') {
  const summary = {
    generated_at_us: 0, datasets: 0, error_lines: 0, alerts, active: alerts,
    by_severity: alerts ? { high: 1, medium: alerts - 1 } : {},
    rule_hits: alerts ? { 'R-001': alerts } : {},
    succeeded_tasks: 0, failed_tasks: 0, timed_tasks: 0, timed_events: 0,
    average_task_us: null, events_per_second: null,
  }
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path.startsWith('/metrics/summary') ? summary : undefined,
    loading: !path.startsWith('/metrics/summary'), error: undefined, reload: vi.fn(),
  }))
  const session = { user: { id: 'fixture', username: 'reader', role: 'auditor' as const }, permissions: [], csrf_token: '' }
  return renderToStaticMarkup(<Overview session={session} search={search} go={vi.fn()} onNavigate={vi.fn()} />)
}

it('没有告警和计时样本时省略分布条并明确显示缺失的指标', () => {
  const html = renderSummary(0)
  expect(html).toContain('此范围没有新建告警')
  expect(html).not.toContain('severity-bar')
  expect(html.match(/<dd>—<\/dd>/g)).toHaveLength(2)
  expect(html).toContain('只读访问')
  expect(html).toMatch(/aria-label="统计操作".*全部时间.*刷新统计/)
})

it('严重性占比以全部告警为分母，缺失级别显示零', () => {
  const html = renderSummary(4)
  expect(html).toContain('25.0%')
  expect(html).toContain('75.0%')
  expect(html.match(/\(0\.0%\)/g)).toHaveLength(2)
  expect(html).toContain('R-001')
})

it('创建时间范围只用于统计请求，来源和待处置列表保留独立查询', () => {
  const html = renderSummary(4, 'from_us=1000000')
  expect(html).toContain('1970-01-01 00:00:01')
  const paths = vi.mocked(business.useAPI).mock.calls.map(([path]) => path)
  expect(paths.filter(path => path.includes('from_us'))).toEqual(['/metrics/summary?from_us=1000000'])
  expect(paths).toContain('/alerts?status=active&limit=3')
  expect(paths).toContain('/log-sources?order=attention&limit=3')
})
