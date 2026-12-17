import { useRef, useState } from 'react'
import { datetimeValue, filterParams, formatTime, useAPI } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { Icon } from '../../shared/ui/Icon'
import { RecentAlerts } from '../analysis/AlertsPanel'
import { RecentSources } from '../sources/SourcesPanel'
import { DeliverySummary } from '../notifications/DeliverySummary'
import { RecentDatasets } from './RecentDatasets'
import { HealthPanel } from './HealthPanel'
import { QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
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

export function Overview({ session, search, go, onNavigate }: DatasetNavigation & { session: Session; search: string }) {
  const query = useAPI<Summary>('/metrics/summary' + (search ? '?' + search : ''))
  const summary = query.data
  const params = new URLSearchParams(search)
  const from = datetimeValue(params.get('from_us'))
  const to = datetimeValue(params.get('to_us'))
  const [expanded, setExpanded] = useState(false)
  const toggle = useRef<HTMLButtonElement>(null)

  function applyRange(range: string) {
    setExpanded(false)
    toggle.current?.focus()
    go(range ? '/?' + range : '/')
  }

  return <div className="overview">
    <div className="overview-header">
      <h1 id="page-heading" tabIndex={-1}>工作台</h1>
      {session.user.role === 'auditor' && <span className="muted">只读访问</span>}
      <div className="actions">
        <button ref={toggle} type="button" aria-expanded={expanded} aria-controls="metrics-range"
          onClick={() => setExpanded(value => !value)}>
          <Icon name="calendar" />{from || to ? '自定义时间' : '全部时间'}<Icon name="down" size={16} />
        </button>
        <button type="button" className="refresh-metrics" disabled={query.loading} onClick={query.reload}>
          <Icon name="refresh" />刷新统计
        </button>
      </div>
    </div>
    <div onKeyDown={event => {
      if (event.key === 'Escape') { setExpanded(false); toggle.current?.focus() }
    }} id="metrics-range" hidden={!expanded} className="panel">
      <form className="filter-form" key={search} method="get" action="/" aria-label="按创建时间筛选统计" onSubmit={event => {
        event.preventDefault()
        applyRange(filterParams(event.currentTarget).toString())
      }}>
        <div className="field field-time">
          <label htmlFor="metrics-from">起始时间（UTC）</label>
          <input id="metrics-from" name="from_us" type="datetime-local" step="1" defaultValue={from} />
        </div>
        <div className="field field-time">
          <label htmlFor="metrics-to">结束时间（UTC）</label>
          <input id="metrics-to" name="to_us" type="datetime-local" step="1" defaultValue={to} />
        </div>
        <button type="submit">应用范围</button>
        <button type="reset" onClick={() => applyRange('')}>全部时间</button>
      </form>
      <small>按记录创建时间筛选，仅影响统计数字和分析概览。</small>
    </div>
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
    <div className="overview-pair">
      <RecentAlerts search={search} onNavigate={onNavigate} />
      <RecentSources session={session} onNavigate={onNavigate} />
    </div>
    <div className={summary ? 'overview-pair' : undefined}>
      {summary && <AnalysisSummary summary={summary} onNavigate={onNavigate} />}
      <div className="panel operations">
        <DeliverySummary onNavigate={onNavigate} />
        <HealthPanel />
      </div>
    </div>
    <RecentDatasets onNavigate={onNavigate} />
  </div>
}

function AnalysisSummary({ summary, onNavigate }: Pick<DatasetNavigation, 'onNavigate'> & { summary: Summary }) {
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
