import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { Shortcuts } from '../../app/Shortcuts'
import { Overview, periodURL, calendarURL } from './Overview'

afterEach(() => { vi.unstubAllEnvs(); vi.restoreAllMocks() })

it.each([
  ['admin', ['sources.manage', 'users.manage'], '采集失败', '待审账号'],
  ['analyst', ['alerts.claim', 'alerts.act'], '待认领', '我负责的'],
  ['auditor', ['audit.read', 'notifications.read'], '审计记录', '投递记录'],
] as const)('工作台按 %s 的实际权限排列常用入口', (role, permissions, first, second) => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: undefined, loading: true, error: undefined, reload: vi.fn() })
  const render = (allowed: string[]) => renderToStaticMarkup(<Shortcuts onNavigate={vi.fn()}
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
  expect(html).not.toContain('告警数量和占比')
  expect(html.match(/<dd>—<\/dd>/g)).toHaveLength(2)
  expect(html).toContain('只读访问')
  expect(html).toMatch(/aria-label="统计操作".*本月.*本年.*刷新统计.*全部时间/)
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

it('统计范围显示微秒精度，不能把同秒内的上下界显示为同一时间', () => {
  expect(renderSummary(1, 'from_us=1&to_us=2')).toContain('1970-01-01 00:00:00.000001 至 1970-01-01 00:00:00.000002 本地时间')
})

it('待处置与投递摘要按共用变更信号刷新，不额外定时读取未变化的列表', () => {
  renderSummary(0)
  const calls = vi.mocked(business.useAPI).mock.calls.filter(([path]) =>
    path.startsWith('/alerts?') || path.startsWith('/notifications/deliveries?'))
  expect(calls).toHaveLength(3)
  expect(calls.every(([, options]) => !options?.pollWhen)).toBe(true)
})

it('审计工作台只在有权限时查询近期记录，并按动作和对象进入只读追溯', () => {
  const query = vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/audit-logs?limit=3' ? { items: [{ id: 'e1', actor_username: 'reader', result: 'denied',
      action: 'rule.publish', object_type: 'rule', object_id: 'R-001', created_at_us: 1 }] } : undefined,
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const render = (permissions: string[]) => renderToStaticMarkup(<Overview search="" go={vi.fn()} onNavigate={vi.fn()}
    session={{ user: { id: 'u', username: 'reader', role: 'auditor' }, permissions, csrf_token: '' }} />)
  expect(render([])).not.toContain('最近审计记录')
  expect(query.mock.calls.some(([path]) => path.startsWith('/audit-logs'))).toBe(false)
  const html = render(['audit.read'])
  expect(html).toMatch(/只读访问.*最近审计记录.*reader.*发布规则.*拒绝/)
  expect(html).toContain('/audit?action=rule.publish&amp;object_type=rule&amp;object_id=R-001')
  expect(html).not.toContain('我负责的')
})

it('分析员看到本人处置范围、个人筛选和负责的告警', () => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path.startsWith('/alerts?') ? { items: [{ id: 'a1', source_host: 'lab-gateway', assignee_id: 'u',
      finding: { severity: 'medium', rule_id: 'R-001', rule_version: 1, group_values: [], trigger_time_us: 1 } }] } : undefined,
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<Overview search="" go={vi.fn()} onNavigate={vi.fn()}
    session={{ user: { id: 'u', username: 'reader', role: 'analyst' }, permissions: ['alerts.act', 'audit.read'], csrf_token: '' }} />)
  expect(html).toContain('仅处置本人负责的告警')
  const shortcuts = renderToStaticMarkup(<Shortcuts onNavigate={vi.fn()}
    session={{ user: { id: 'u', username: 'reader', role: 'analyst' }, permissions: ['alerts.act'], csrf_token: '' }} />)
  expect(shortcuts).toContain('/alerts?status=acknowledged&amp;assignee_id=u')
  expect(html).toContain('class="my-alert">我负责')
  expect(html).toContain('lab-gateway')
  expect(html).not.toContain('最近审计记录')
})

it('快捷日期以本地午夜和周一为起点，覆盖跨年', () => {
  const now = new Date('2027-01-04T01:00:00+08:00')
  const end = Date.UTC(2027, 0, 4) * 1000 - 1
  expect(periodURL(now, 1)).toBe('/?from_us=' + Date.UTC(2027, 0, 3) * 1000 + '&to_us=' + end)
  expect(periodURL(now, 7)).toBe('/?from_us=' + Date.UTC(2026, 11, 28) * 1000 + '&to_us=' + end)
})

it('北京时间周一凌晨按本地日期计算今日和本周', () => {
  vi.stubEnv('TZ', 'Asia/Shanghai')
  const now = new Date('2027-01-04T01:00:00+08:00')
  expect(periodURL(now, 1)).toBe('/?from_us=' + Date.UTC(2027, 0, 3, 16) * 1000 + '&to_us=' + (Date.UTC(2027, 0, 4, 16) * 1000 - 1))
  expect(periodURL(now, 7)).toBe(calendarURL('2027-01-04', '2027-01-10'))
})

it.each([['2026-03-08', 23], ['2026-11-01', 25]] as const)('夏令时切换日 %s 覆盖完整自然日', (date, hours) => {
  vi.stubEnv('TZ', 'America/New_York')
  const url = calendarURL(date, date)
  expect(periodURL(new Date(date + 'T12:00:00'), 1)).toBe(url)
  const params = new URLSearchParams(url.slice(2))
  expect(Number(params.get('to_us')) - Number(params.get('from_us')) + 1).toBe(hours * 3600_000_000)
})

it('按命中数显示规则并提供全部时段的告警入口', () => {
  const html = renderSummary(4)
  expect(html).toContain('规则命中排名')
  expect(html).toContain('href="/alerts?rule_id=R-001"')
  expect(html).toContain('告警数量和占比')
})

it('日历按本地时间闭区间处理闰月、年末和单日，避免本地时差和微秒舍入', () => {
  const leap = new Date('2028-02-29T23:59:59Z')
  expect(periodURL(leap, 'month')).toBe(calendarURL('2028-02-01', '2028-02-29'))
  expect(periodURL(leap, 'year')).toBe(calendarURL('2028-01-01', '2028-12-31'))
  expect(calendarURL('1970-01-01', '1970-01-01')).toBe('/?from_us=0&to_us=86399999999')
  expect(calendarURL('9999-12-31', '9999-12-31')).toContain('to_us=253402300799999999')
})
