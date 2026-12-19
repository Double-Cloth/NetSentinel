import { Button, Space } from 'antd'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { useRef, useState } from 'react'
import { datetimeValue, formatTime, useAPI } from '../../shared/api/business'
import { roleNames, roleSummary, type Session } from '../../shared/api/session'
import { Icon } from '../../shared/ui/Icon'
import { RecentAlerts } from '../analysis/AlertsPanel'
import { RecentSources } from '../sources/SourcesPanel'
import { DeliverySummary } from '../notifications/DeliverySummary'
import { settingsPath } from '../notifications/delivery'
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
const levels = ['critical', 'high', 'medium', 'low']

function Shortcuts({ session, onNavigate }: Pick<Navigation, 'onNavigate'> & { session: Session }) {
  const links = {
    admin: [
      ['sources.manage', '/sources?health=failed', '采集失败', 'server'],
      ['users.manage', '/settings?status=pending', '待审账号', 'users'],
    ],
    analyst: [
      ['alerts.claim', '/alerts?status=open', '待认领', 'bell'],
      ['alerts.act', '/alerts?status=acknowledged&assignee_id=' + encodeURIComponent(session.user.id), '我负责的', 'task'],
    ],
    auditor: [
      ['audit.read', '/audit', '审计记录', 'audit'],
      ['notifications.read', settingsPath, '投递记录', 'bell'],
    ],
  } as const
  return <nav className="role-shortcuts" aria-label="常用操作">
    {links[session.user.role].map(([permission, href, label, icon]) => session.permissions.includes(permission) &&
      <Button ghost key={href} href={href} icon={<Icon name={icon} size={16} />} onClick={event => onNavigate(event, href)}>{label}</Button>)}
  </nav>
}

export function Overview({ session, search, go, onNavigate }: Navigation & { session: Session; search: string }) {
  const query = useAPI<Summary>('/metrics/summary' + (search ? '?' + search : ''), { retainOnRefresh: true, refreshAfterPurge: true })
  const summary = query.data
  const audit = session.user.role === 'auditor' && session.permissions.includes('audit.read')
  const params = new URLSearchParams(search)
  const from = datetimeValue(params.get('from_us'))
  const to = datetimeValue(params.get('to_us'))
  const [expanded, setExpanded] = useState(false)
  const toggle = useRef<HTMLButtonElement>(null)

  function applyRange(range: string) {
    setExpanded(false)
    toggle.current?.focus()
    go(range)
  }

  return <div className="overview">
    <div className="overview-header">
      <h1 id="page-heading" tabIndex={-1}>工作台</h1>
      <Space.Compact className="stats-actions" role="group" aria-label="统计操作">
        <Button ref={toggle} aria-expanded={expanded} aria-controls="metrics-range"
          onKeyDown={event => { if (event.key === 'Escape') setExpanded(false) }}
          onClick={() => setExpanded(value => !value)}>
          <Icon name="calendar" />{from || to ? '自定义时间' : '全部时间'}<Icon name="down" />
        </Button>
        <Button type="primary" icon={<Icon name="refresh" />} loading={query.loading} onClick={query.reload}>
          刷新统计
        </Button>
      </Space.Compact>
    </div>
    <div onKeyDown={event => {
      if (event.key === 'Escape') { setExpanded(false); toggle.current?.focus() }
    }} id="metrics-range" hidden={!expanded} className="panel">
      <FilterForm path="/" params={params} label="按创建时间筛选统计" button="应用范围" inline time
        go={target => applyRange(target)} />
      <small>按记录创建时间筛选，仅影响统计数字和分析概览。</small>
    </div>
    <section className="role-banner" aria-labelledby="role-heading">
      <img src="/shield.svg" width="46" height="50" alt="" />
      <div>
        <h2 id="role-heading">{roleNames[session.user.role]}</h2>
        <p>{roleSummary[session.user.role]}</p>
      </div>
      <Shortcuts session={session} onNavigate={onNavigate} />
    </section>
    {(from || to) && <p className="range-note">统计与分析概览 · {from.replace('T', ' ') || '不限起点'} 至 {to.replace('T', ' ') || '不限终点'} UTC</p>}
    <div className="panel metrics" aria-label="分析统计" role="region">
      <QueryState {...query} retry={query.reload} />
      {summary && <dl className="metric-values">
        <div><dt><Icon name="bell" size={23} />待处置 / 全部告警</dt><dd>{number.format(summary.active)} <span>/ {number.format(summary.alerts)}</span></dd></div>
        <div><dt><Icon name="database" size={23} />数据集</dt><dd>{number.format(summary.datasets)}</dd></div>
        <div><dt><Icon name="clock" size={23} />平均任务耗时</dt><dd>{summary.average_task_us === null ? '—' : <>{number.format(summary.average_task_us / 1000)} <span>ms</span></>}</dd></div>
        <div><dt><Icon name="pulse" size={23} />吞吐（事件/秒）</dt><dd>{summary.events_per_second === null ? '—' : number.format(summary.events_per_second)}</dd></div>
      </dl>}
    </div>
    {summary && summary.datasets === 0 && <p className="range-note">当前统计范围没有日志输入，请同时核对采集计划和最近成功时间。</p>}
    {audit && <div className="overview-pair">
      <RecentAudit onNavigate={onNavigate} />
      <div className="panel"><DeliverySummary onNavigate={onNavigate} /></div>
    </div>}
    <div className="overview-pair">
      <RecentAlerts session={session} search={search} onNavigate={onNavigate} />
      <RecentSources session={session} onNavigate={onNavigate} />
    </div>
    <div className={summary && !audit ? 'overview-operations' : 'overview-pair'}>
      {summary && <AnalysisSummary summary={summary} onNavigate={onNavigate} />}
      {!audit && <div className="panel"><DeliverySummary onNavigate={onNavigate} /></div>}
      <div className="panel"><HealthPanel /></div>
    </div>
    <RecentDatasets onNavigate={onNavigate} />
  </div>
}

function AnalysisSummary({ summary, onNavigate }: Pick<Navigation, 'onNavigate'> & { summary: Summary }) {
  const hits = Object.entries(summary.rule_hits).sort(([a, x], [b, y]) => y - x || a.localeCompare(b))
  return <section className="panel overview-metrics" aria-labelledby="metrics-heading">
    <div className="section-heading">
      <h2 id="metrics-heading">分析概览</h2>
      <a href="/tasks?status=failed" onClick={event => onNavigate(event, '/tasks?status=failed')}>全部失败任务<Icon name="arrow" size={16} /></a>
    </div>
    {summary.alerts > 0 ? <>
      <div className="distribution">
        <div className="severity-bar" aria-hidden="true">
          {levels.map(level => <span key={level} data-level={level} style={{ flexGrow: summary.by_severity[level] ?? 0 }} />)}
        </div>
        <span>共 {number.format(summary.alerts)} 条</span>
      </div>
      <ul className="severity-list">{levels.map(level => {
        const count = summary.by_severity[level] ?? 0
        return <li key={level} data-level={level}>{severityNames[level]} <strong>{number.format(count)}</strong>
          <span>({(count / summary.alerts * 100).toFixed(1)}%)</span></li>
      })}</ul>
    </> : <p className="muted">此范围没有新建告警。</p>}
    <dl className="execution-status">
      <div><dt><Icon name="check" />任务成功</dt><dd>{number.format(summary.succeeded_tasks)}</dd></div>
      <div><dt><Icon name="error" />任务失败</dt><dd>{number.format(summary.failed_tasks)}</dd></div>
      <div><dt><Icon name="warning" />解析错误</dt><dd>{number.format(summary.error_lines)} 行</dd></div>
    </dl>
    {hits.length > 0 && <details><summary>按规则查看命中数（{hits.length}）</summary>
      <dl className="rule-counts">{hits.map(([id, count]) => <div className="overview-row" key={id}>
        <dt><code>{id}</code></dt><dd>{number.format(count)} 条告警</dd>
      </div>)}</dl>
    </details>}
    <details>
      <summary>统计口径</summary>
      <p>范围含首尾，只筛选统计和分析概览中各项记录的创建时间。告警按正式记录统计，含已关闭和误报。待处置包括已认领。复用告警不重复计数，命中数按规则 ID 合并各版本。</p>
      <p>计时样本包括 {summary.timed_tasks} 次成功执行，共处理 {number.format(summary.timed_events)} 条事件，含重跑和回放前缀。耗时从领取到完成，不含排队。吞吐为总事件数除以总执行秒数。没有有效耗时时显示“—”。</p>
    </details>
    <p role="status" className="muted">统计更新于 {formatTime(summary.generated_at_us)}</p>
  </section>
}
