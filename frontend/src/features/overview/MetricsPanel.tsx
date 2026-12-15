import { datetimeValue, filterParams, formatTime, useAPI } from '../../shared/api/business'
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

export function MetricsPanel({ search, go, onNavigate }: DatasetNavigation & { search: string }) {
  const params = new URLSearchParams(search)
  const query = useAPI<Summary>('/metrics/summary' + (search ? '?' + search : ''))
  const summary = query.data
  const hits = summary ? Object.entries(summary.rule_hits).sort(([a, x], [b, y]) => y - x || a.localeCompare(b)) : []
  return <section className="panel overview-metrics" aria-labelledby="metrics-heading">
    <div className="section-heading">
      <h2 id="metrics-heading">分析概览</h2>
      <button type="button" disabled={query.loading} onClick={query.reload}>刷新统计</button>
    </div>
    <form className="filter-form" key={search} method="get" action="/" aria-label="按创建时间筛选统计" onSubmit={event => {
      event.preventDefault()
      const range = filterParams(event.currentTarget).toString()
      go(range ? '/?' + range : '/')
    }}>
      <div className="field field-time">
        <label htmlFor="metrics-from">起始时间（UTC）</label>
        <input id="metrics-from" name="from_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('from_us'))} />
      </div>
      <div className="field field-time">
        <label htmlFor="metrics-to">结束时间（UTC）</label>
        <input id="metrics-to" name="to_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('to_us'))} />
      </div>
      <button type="submit">应用范围</button>
      <button type="reset" className="secondary" onClick={() => { if (search) go('/') }}>全部时间</button>
    </form>
    <QueryState {...query} retry={query.reload} />
    {summary && <>
      <dl className="metric-values">
        <div><dt>数据集</dt><dd>{number.format(summary.datasets)}</dd></div>
        <div><dt>待处置 / 全部告警</dt><dd>{number.format(summary.active)} / {number.format(summary.alerts)}</dd></div>
        <div><dt>平均任务耗时</dt><dd>{summary.average_task_us === null ? '—' : `${number.format(summary.average_task_us / 1000)} ms`}</dd></div>
        <div><dt>吞吐（事件/秒）</dt><dd>{summary.events_per_second === null ? '—' : number.format(summary.events_per_second)}</dd></div>
      </dl>
      <div className="overview-row execution-status">
        <span>任务成功 {summary.succeeded_tasks} · 失败 {summary.failed_tasks} · 解析错误 {summary.error_lines} 行</span>
        <a href="/tasks?status=failed" onClick={event => onNavigate(event, '/tasks?status=failed')}>全部失败任务</a>
      </div>
      {summary.alerts > 0 ? <>
        <div className="severity-list">{levels.map(level => <span key={level}>{severityNames[level]} {summary.by_severity[level] ?? 0}</span>)}</div>
        <details><summary>按规则查看命中数（{hits.length}）</summary>
          <dl className="rule-counts">{hits.map(([id, count]) => <div className="overview-row" key={id}>
            <dt><code>{id}</code></dt><dd>{number.format(count)} 条告警</dd>
          </div>)}</dl>
        </details>
      </> : <p className="muted">此范围没有新建告警。</p>}
      <details>
        <summary>统计口径</summary>
        <p>范围含首尾，只筛选本区各项记录的创建时间。告警按正式记录统计，含已关闭和误报。待处置包括已认领。复用告警不重复计数，命中数按规则 ID 合并各版本。</p>
        <p>计时样本包括 {summary.timed_tasks} 次成功执行，共处理 {number.format(summary.timed_events)} 条事件，含重跑和回放前缀。耗时从领取到完成，不含排队。吞吐为总事件数除以总执行秒数。没有有效耗时时显示“—”。</p>
      </details>
      <p role="status" className="muted">统计更新于 {formatTime(summary.generated_at_us)}</p>
    </>}
  </section>
}
