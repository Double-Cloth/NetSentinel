import { TimeRange } from '../../shared/ui/FilterPanel'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useAPI, requestAPI, errorMessage, formatTime, filterParams, type Page } from '../../shared/api/business'
import { Pagination, QueryState } from '../../shared/ui/QueryState'
import { formats, classifications, type Dataset, type LogEvent, type RawLine } from './types'
import type { Session } from '../../shared/api/session'
import type { DatasetNavigation } from './DatasetsPanel'

export function DatasetDetail({ id, session, search, onNavigate, go }: DatasetNavigation & { session: Session; id: string; search: string }) {
  const dataset = useAPI<Dataset>(`/datasets/${encodeURIComponent(id)}`)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState('')
  async function deleteDataset() {
    if (deleting || !dataset.data || dataset.data.deleted) return
    if (!window.confirm(`确定删除「${dataset.data.source_host}」于 ${formatTime(dataset.data.created_at_us)} 创建的数据集吗？删除后将从列表和统计中移除，不能用于新复核或沙箱。同一输入无法再次补录。历史任务、原文和证据仍保留，定时采集不受影响。`)) return
    setDeleting(true)
    setDeleteError('')
    try {
      await requestAPI(`/datasets/${encodeURIComponent(id)}`, { method: 'DELETE' }, session.csrf_token)
      dataset.reload()
    } catch (error) {
      setDeleteError(errorMessage(error))
    } finally {
      setDeleting(false)
    }
  }
  const batch = dataset.data?.batch
  const params = new URLSearchParams(search)
  const view = params.get('view') === 'lines' ? 'lines' : 'events'
  const queryParams = new URLSearchParams(params)
  queryParams.delete('view'); queryParams.delete('line')
  if (!queryParams.has('limit')) queryParams.set('limit', '25')
  const query = useAPI<Page<LogEvent> | Page<RawLine>>(`/datasets/${encodeURIComponent(id)}/${view}?${queryParams}`)
  function update(next: URLSearchParams) { go(`/datasets/${id}?${next}`) }
  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); const next = filterParams(event.currentTarget); next.set('view', view); update(next)
  }
  const trigger = useRef<HTMLElement | null>(null)
  function openLine(line: number) {
    trigger.current = document.activeElement as HTMLElement
    const next = new URLSearchParams(params)
    next.set('line', String(line))
    update(next)
    window.requestAnimationFrame(() => document.getElementById('raw-line-heading')?.focus())
  }
  function closeLine() {
    const next = new URLSearchParams(params)
    next.delete('line')
    update(next)
    window.requestAnimationFrame(() => {
      const target = trigger.current?.isConnected ? trigger.current : document.getElementById('dataset-content')
      target?.focus()
    })
  }
  return <>
    {params.has('line') && <RawLinePanel key={params.get('line')} id={id} line={params.get('line')!} onClose={closeLine} />}
    <QueryState {...dataset} retry={dataset.reload} />
    {dataset.data && <section className="panel" aria-labelledby="dataset-summary">
      <div className="section-heading">
        <h2 id="dataset-summary">{dataset.data.source_host} · {formats[dataset.data.format]}</h2>
        {dataset.data.status === 'ready' && <a href={`/tasks?dataset_id=${id}`} onClick={event => onNavigate(event, `/tasks?dataset_id=${id}`)}>查看此输入的分析任务</a>}
      </div>
      {dataset.data.deleted ? <p role="status">已删除，当前仅供历史查阅。原文和证据仍保留。</p>
        : session.permissions.includes('datasets.delete') && <button type="button" className="danger" disabled={deleting} onClick={deleteDataset}>{deleting ? '正在删除…' : '删除数据集'}</button>}
      {deleteError && <p className="error-message" role="alert">{deleteError}</p>}
      <p>{dataset.data.status === 'ready' ? '就绪' : '无有效事件，不能用于分析'} · 共 {dataset.data.total_lines} 行，有效 {dataset.data.valid_lines}，异常 {dataset.data.error_lines}，忽略 {dataset.data.ignored_lines}</p>
      <p>创建于 {formatTime(dataset.data.created_at_us)}{dataset.data.year ? ` · 年份 ${dataset.data.year} / 时区 ${dataset.data.timezone}` : ''}</p>
      {batch && <p><a href={'/settings/sources/' + batch.source_id} onClick={event => onNavigate(event, '/settings/sources/' + batch.source_id)}>查看日志源</a> · 代次 <code>{batch.generation}</code> · 字节区间 [{batch.start_offset}, {batch.end_offset})</p>}
      <details><summary>快照身份与版本</summary><p>数据集：<code>{id}</code><br />解析器：<code>{dataset.data.parser_version}</code><br />摘要：<code>{dataset.data.digest}</code></p></details>
      {dataset.data.error_lines > 0 && <p className="diagnostic" data-tone="warning">
        异常行占比 {(100 * dataset.data.error_lines / dataset.data.total_lines).toFixed(1)}% · <a
          href={`/datasets/${id}?view=lines&classification=error`}
          onClick={event => onNavigate(event, `/datasets/${id}?view=lines&classification=error`)}>查看异常行</a>
      </p>}
    </section>}
    <nav className="view-links" aria-label="数据集详情视图">
      <a href={`/datasets/${id}?view=events`} aria-current={view === 'events' ? 'page' : undefined} onClick={event => onNavigate(event, `/datasets/${id}?view=events`)}>有序事件</a>
      <a href={`/datasets/${id}?view=lines`} aria-current={view === 'lines' ? 'page' : undefined} onClick={event => onNavigate(event, `/datasets/${id}?view=lines`)}>原始行与诊断</a>
    </nav>
    <search><form key={`${id}:${search}`} className="filter-form" method="get" action={`/datasets/${id}`} aria-label="筛选数据集内容" onSubmit={filter}>
      {view === 'events' ? <>
        <div className="field"><label htmlFor="event-ip">来源 IP</label><input id="event-ip" name="src_ip" defaultValue={params.get('src_ip') ?? ''} spellCheck={false} /></div>
        <div className="field"><label htmlFor="event-user">事件用户名</label><input id="event-user" name="username" defaultValue={params.get('username') ?? ''} spellCheck={false} /></div>
        <TimeRange prefix="event" params={params} />
      </> : <div className="field"><label htmlFor="line-classification">行分类</label><select id="line-classification" name="classification" defaultValue={params.get('classification') ?? ''}><option value="">全部行</option>{Object.entries(classifications).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></div>}
      <button type="submit">筛选{view === 'events' ? '事件' : '原始行'}</button><button type="reset" onClick={() => update(new URLSearchParams({ view }))}>清除筛选</button>
    </form></search>
    <section className="panel" aria-labelledby="dataset-content">
      <div className="section-heading"><h2 id="dataset-content" tabIndex={-1}>{view === 'events' ? '有序事件' : '原始行与诊断'}</h2><button type="button" disabled={query.loading} onClick={query.reload}>刷新内容</button></div>
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? <p>没有符合条件的{view === 'events' ? '事件' : '原始行'}。</p> : <div className="table-scroll" role="region" aria-label="数据集内容表" tabIndex={0}><table className="data-table">
          {view === 'events' ? <><thead><tr><th scope="col">序号 / 时间（UTC）</th><th scope="col">类型 / 来源 IP</th><th scope="col">用户 / HTTP</th><th scope="col">原始证据</th></tr></thead><tbody>{(query.data.items as LogEvent[]).map(event => <tr key={event.event_id}><td>#{event.event_index}<br />{formatTime(event.event_time_us)}<details><summary>UTC 微秒</summary><code>{event.event_time_us}</code></details></td><td>{event.kind}<br />{event.src_ip}</td><td>{event.user?.name ?? '—'}{event.http && <><br />{event.http.method} {event.http.path}<br />HTTP {event.http.status}</>}</td><td><button type="button" onClick={() => openLine(event.raw_ref.line_no)}>查看第 {event.raw_ref.line_no} 行</button></td></tr>)}</tbody></> : <><thead><tr><th scope="col">原行号</th><th scope="col">分类 / 诊断码</th><th scope="col">字节偏移 / 长度</th><th scope="col">原文</th></tr></thead><tbody>{(query.data.items as RawLine[]).map(line => <tr key={line.line_no}><th scope="row">{line.line_no}</th><td>{classifications[line.classification]}<br /><code>{line.code || '—'}</code></td><td>{line.byte_offset} / {line.byte_length}</td><td><button type="button" onClick={() => openLine(line.line_no)}>查看第 {line.line_no} 行</button></td></tr>)}</tbody></>}
        </table></div>}
        <Pagination offset={query.data.offset} pageSize={query.data.limit} count={query.data.items.length} hasMore={query.data.has_more} onPage={value => { const next = new URLSearchParams(params); next.set('offset', String(value)); update(next) }} />
      </>}
    </section>
  </>
}

function RawLinePanel({ id, line, onClose }: { id: string; line: string; onClose: () => void }) {
  const query = useAPI<RawLine>(`/datasets/${encodeURIComponent(id)}/lines/${encodeURIComponent(line)}`)
  useEffect(() => { document.getElementById('raw-line-heading')?.focus() }, [])
  return <section className="panel" aria-labelledby="raw-line-heading" onKeyDown={event => { if (event.key === 'Escape') onClose() }}>
    <div className="section-heading"><h2 id="raw-line-heading" tabIndex={-1}>第 {line} 行原文</h2>
      <button type="button" onClick={onClose}>收起原文</button>
    </div><QueryState {...query} retry={query.reload} />
    {query.data && <><p>{classifications[query.data.classification]} · {query.data.code || '无诊断错误'} · 字节偏移 {query.data.byte_offset} / 长度 {query.data.byte_length}</p><pre className="raw-line">{query.data.text}</pre><details><summary>原文 SHA-256</summary><code>{query.data.raw_hash}</code></details></>}
  </section>
}
