import { Button, DatePicker, Empty, Modal, Tabs, Tooltip } from 'antd'
import dayjs from 'dayjs'
import 'dayjs/locale/zh-cn'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { useState, type CSSProperties } from 'react'
import { filterTime, formatTime, useAPI } from '../../shared/api/business'
import { roleNames, roleSummary, type Session } from '../../shared/api/session'
import { Icon } from '../../shared/ui/Icon'
import { RecentAlerts } from './RecentAlerts'
import { RecentSources } from './RecentSources'
import { DeliverySummary } from '../notifications/DeliverySummary'
import { RecentAudit } from './RecentAudit'
import { RecentDatasets } from './RecentDatasets'
import { HealthPanel } from './HealthPanel'
import { QueryState } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import { severityNames } from '../analysis/types'

interface Summary {
  generated_at_us: number
  datasets: number
  error_lines: number
  alerts: number
  active: number
  by_severity: Record<string, number>
  rule_hits: Record<string, number>
  succeeded_tasks: number
  failed_tasks: number
  timed_tasks: number
  timed_events: number
  average_task_us: number | null
  events_per_second: number | null
}

const number = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 2 })
const periods = [['今日', 1], ['本周', 7], ['本月', 'month'], ['本年', 'year']] as const

function datesURL(start: number, end: number) {
  return '/?from_us=' + BigInt(start) * 1000n + '&to_us=' + (BigInt(end) * 1000n - 1n)
}

// 按本地自然日计算，右端点取下一周期零点前的最后一微秒。
export function periodURL(now: Date, period: typeof periods[number][1]) {
  const year = now.getFullYear()
  const month = now.getMonth()
  if (period === 'year') return datesURL(new Date(year, 0).getTime(), new Date(year + 1, 0).getTime())
  if (period === 'month') return datesURL(new Date(year, month).getTime(), new Date(year, month + 1).getTime())
  const start = now.getDate() - (period === 7 ? (now.getDay() + 6) % 7 : 0)
  return datesURL(new Date(year, month, start).getTime(), new Date(year, month, start + period).getTime())
}

export function calendarURL(from: string, to: string) {
  // 夏令时切换日可能只有 23 小时或长达 25 小时。
  const end = new Date(to + 'T00:00:00')
  end.setDate(end.getDate() + 1)
  end.setHours(0, 0, 0, 0)
  return datesURL(Date.parse(from + 'T00:00:00'), end.getTime())
}

function StatisticsRange({ search, go }: Pick<Navigation, 'go'> & { search: string }) {
  const [precise, setPrecise] = useState(false)
  const params = new URLSearchParams(search)
  const from = filterTime(params.get('from_us'))
  const to = filterTime(params.get('to_us'))
  const start = /^\d{4}-/.test(from) ? from.slice(0, 10) : ''
  const end = /^\d{4}-/.test(to) ? to.slice(0, 10) : ''
  const now = new Date()
  const active = '/?from_us=' + params.get('from_us') + '&to_us=' + params.get('to_us')
  const fullDays = start && end && calendarURL(start, end) === active
  return <>
    <div className="stats-actions" role="group" aria-label="统计操作">
      <div className="periods">
        {periods.map(([label, period]) =>
          <button type="button" key={label} aria-pressed={periodURL(now, period) === active}
            onClick={() => go(periodURL(new Date(), period))}>{label}</button>)}
      </div>
      <DatePicker.RangePicker classNames={{ popup: { root: 'stats-calendar' } }} placement="bottomRight"
        placeholder={['开始日期', '结束日期']} format="YYYY-MM-DD"
        value={[start ? dayjs(start) : null, end ? dayjs(end) : null]}
        onChange={(_, [first, last]) => go(first && last ? calendarURL(first, last) : '/')}
        renderExtraFooter={() => <span>按本地自然日统计，含首尾两天</span>} />
      <Button type="text" aria-label="精确时间筛选" title="精确时间筛选（本地时间）" icon={<Icon name="clock" size={16} />}
        onClick={() => setPrecise(true)} />
    </div>
    {search && !fullDays && <p className="range-note">统计范围 · {from || '不限起点'} 至 {to || '不限终点'} 本地时间</p>}
    <Modal centered open={precise} title="精确时间筛选" footer={null} width={640} getContainer=".ant-app" destroyOnHidden onCancel={() => setPrecise(false)}>
      <div className="filter-dialog">
        <FilterForm path="/" params={params} label="按创建时间筛选统计" button="应用范围" inline time
          go={range => { setPrecise(false); go(range) }} />
      </div>
    </Modal>
  </>
}

export function Overview({ session, search, go, onNavigate }: Navigation & { session: Session; search: string }) {
  const query = useAPI<Summary>('/metrics/summary' + (search ? '?' + search : ''), { refreshAfterPurge: true })
  const summary = query.data
  const audit = session.user.role === 'auditor' && session.permissions.includes('audit.read')
  const [tab, setTab] = useState('alerts')

  return <div className="overview">
    <h1 className="visually-hidden" id="page-heading" tabIndex={-1}>工作台</h1>
    <div className="visually-hidden">{roleNames[session.user.role]} · {roleSummary[session.user.role]}</div>
    <QueryState {...query} />
    {summary && <Metrics summary={summary} />}
    <section className="panel analysis" aria-label="分析概览">
      <StatisticsRange search={search} go={go} />
      {summary && <AnalysisSummary tab={tab} onTab={setTab} summary={summary} onNavigate={onNavigate} />}
      <div className="analysis-foot">
        <div className="actions">
          {summary && <small role="status">统计更新于 {formatTime(summary.generated_at_us)}</small>}
          <Button type="text" aria-label="刷新统计" title="刷新统计" icon={<Icon name="refresh" size={16} />}
            loading={query.loading} onClick={query.reload} />
        </div>
        <Button type="link" onClick={() => go('/')} disabled={!search}>全部时间</Button>
      </div>
    </section>
    {audit && <div className="overview-pair">
      <RecentAudit onNavigate={onNavigate} />
      <div className="panel"><DeliverySummary onNavigate={onNavigate} /></div>
    </div>}
    <div className="overview-pair">
      <RecentAlerts session={session} search={search} onNavigate={onNavigate} />
      <RecentSources session={session} onNavigate={onNavigate} />
    </div>
    <div className={audit ? '' : 'overview-pair'}>
      {!audit && <div className="panel"><DeliverySummary onNavigate={onNavigate} /></div>}
      <div className="panel"><HealthPanel /></div>
    </div>
    <RecentDatasets onNavigate={onNavigate} />
  </div>
}

function Metrics({ summary: s }: { summary: Summary }) {
  const cards = [
    { title: '待处置告警', value: s.active, note: '包括已认领、尚未关闭的告警。', footer: '全部告警', count: s.alerts },
    { title: '数据集', value: s.datasets, note: '统计范围内创建的日志批次和补录文件。', footer: '解析错误行', count: s.error_lines },
    { title: '平均任务耗时', value: s.average_task_us === null ? null : s.average_task_us / 1000,
      unit: 'ms', note: '从任务领取到完成，不含排队时间。', footer: '计时任务', count: s.timed_tasks },
    { title: '吞吐', value: s.events_per_second, unit: '事件/秒',
      note: '计时事件总数除以执行总秒数。', footer: '计时事件', count: s.timed_events },
  ]
  return <div role="region" aria-label="分析统计" className="metric-values">
    {cards.map(card => <div className="panel" key={card.title}>
      <dl>
        <dt>{card.title}<Tooltip title={card.note} trigger={['focus', 'hover', 'click']}>
          <button type="button" aria-label={card.title + '统计说明'}><Icon name="info" size={15} /></button>
        </Tooltip></dt>
        <dd>{card.value === null ? '—' : <>{number.format(card.value)}{card.unit && <span> {card.unit}</span>}</>}</dd>
        <dt>{card.footer}</dt><dd>{number.format(card.count)}</dd>
      </dl>
    </div>)}
  </div>
}

type Bar = { label: string; count: number }

function Distribution({ bars, label }: { bars: Bar[]; label: string }) {
  const total = bars.reduce((sum, bar) => sum + bar.count, 0)
  if (!total) return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE}
    description={label === '告警' ? '此范围没有新建告警。' : '此范围没有已结束的任务。'} />
  const peak = Math.max(...bars.map(bar => bar.count))
  const step = Math.ceil(peak / 4)
  const ticks = Math.ceil(peak / step)
  return <figure className="distribution"
    style={{ '--axis-width': (number.format(ticks * step).length + 2) + 'ch' } as CSSProperties}
    aria-label={label + '数量和占比'}>
    <div className="axis" aria-hidden="true">
      {Array.from({ length: ticks + 1 }, (_, i) => <span key={i}>{number.format((ticks - i) * step)}</span>)}
    </div>
    {bars.map(({ label, count }) => <div className="bar" key={label}>
      <div className="column" style={{ height: count / (ticks * step) * 100 + '%' }}>
        <strong>{number.format(count)}</strong>
      </div>
      <div className="bar-caption">{label} <span>({(count / total * 100).toFixed(1)}%)</span></div>
    </div>)}
  </figure>
}

function AnalysisSummary({ summary, onNavigate, tab, onTab }: Pick<Navigation, 'onNavigate'> & {
  summary: Summary; tab: string; onTab: (tab: string) => void
}) {
  const hits = Object.entries(summary.rule_hits).sort(([a, x], [b, y]) => y - x || a.localeCompare(b))
  const alerts = ['low', 'medium', 'high', 'critical'].map(level => ({
    label: severityNames[level] + (level === 'critical' ? '' : '危'), count: summary.by_severity[level] ?? 0,
  }))
  const tasks = [{ label: '成功', count: summary.succeeded_tasks }, { label: '失败', count: summary.failed_tasks }]
  return <>
    <Tabs size="large" activeKey={tab} onChange={onTab} items={[
      { key: 'alerts', label: '告警分布', children: <div className="analysis-body">
        <Distribution bars={alerts} label="告警" />
        <section className="ranking">
          <h2>规则命中排名</h2>
          {hits.length ? <ol>{hits.map(([id, count]) => {
            const href = '/alerts?rule_id=' + encodeURIComponent(id)
            return <li key={id}>
              <a href={href} title="查看此规则的全部告警" onClick={event => onNavigate(event, href)}>{id}</a>
              <span>{number.format(count)}</span>
            </li>
          })}</ol> : <p className="muted">暂无命中记录</p>}
        </section>
      </div> },
      { key: 'tasks', label: '任务执行', children: <div className="analysis-body">
        <Distribution bars={tasks} label="任务" />
        <section className="ranking">
          <h2>任务结果</h2>
          <p>任务成功　{number.format(summary.succeeded_tasks)}</p>
          <p>任务失败　{number.format(summary.failed_tasks)}</p>
          <a href="/tasks?status=failed" onClick={event => onNavigate(event, '/tasks?status=failed')}>全部失败任务<Icon name="arrow" size={14} /></a>
        </section>
      </div> },
    ]} />
    {summary.datasets === 0 && <p className="range-note">当前统计范围没有日志输入，请同时核对采集计划和最近成功时间。</p>}
    <details className="stats-info"><summary>统计口径</summary>
      <p>只统计创建时间在范围内的记录，包含首尾。告警含已关闭和误报，复用告警不重复计数。规则命中数按规则 ID 合并各版本，点击编号可查看该规则全部时段的告警。</p>
      <p>计时样本包括 {summary.timed_tasks} 次成功执行，共处理 {number.format(summary.timed_events)} 条事件，含重跑和回放前缀。没有有效耗时时显示“—”。</p>
    </details>
  </>
}
