import { FilterPanel } from '../../shared/ui/FilterPanel'
import type { FormEvent } from 'react'
import { useAPI, formatTime, datetimeValue, filterParams, type Page } from '../../shared/api/business'
import { Pagination, QueryState } from '../../shared/ui/QueryState'

interface AuditEntry { id: string; actor_id: string; actor_username: string; action: string; object_type: string; object_id: string; request_id: string; change: unknown; result: string; created_at_us: number }

export function AuditPanel({ search, onSearch }: { search: string; onSearch: (search: string) => void }) {
  const params = new URLSearchParams(search)
  const offset = Number(params.get('offset') ?? 0)
  const query = useAPI<Page<AuditEntry>>(`/audit-logs?${params.toString()}`)
  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const next = filterParams(event.currentTarget)
    onSearch(next.toString())
  }
  return <>
    <p className="page-description">按操作者、动作或对象查询审计记录。时间均为 UTC，变更摘要不含密码和会话凭据。</p>
    <FilterPanel params={params}><form key={search} className="filter-form" method="get" action="/audit" onSubmit={filter} aria-label="筛选审计">
      <div className="filter-fields">
        <div className="field"><label htmlFor="audit-actor">操作者 ID</label><input id="audit-actor" name="actor_id" defaultValue={params.get('actor_id') ?? ''} /></div>
        <div className="field"><label htmlFor="audit-action">动作</label><input id="audit-action" name="action" defaultValue={params.get('action') ?? ''} placeholder="例如 users.create" /></div>
        <div className="field"><label htmlFor="audit-object">对象 ID</label><input id="audit-object" name="object_id" defaultValue={params.get('object_id') ?? ''} /></div>
        <div className="field"><label htmlFor="audit-object-type">对象类型</label><input id="audit-object-type" name="object_type" defaultValue={params.get('object_type') ?? ''} /></div>
      </div>
      <div className="field field-time"><label htmlFor="audit-from">起始时间（UTC）</label><input id="audit-from" name="from_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('from_us'))} /></div>
      <div className="field field-time"><label htmlFor="audit-to">结束时间（UTC）</label><input id="audit-to" name="to_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('to_us'))} /></div>
      <button type="submit">筛选审计</button><button type="button" onClick={() => onSearch('')}>清除筛选</button>
    </form></FilterPanel>
    <section className="panel" aria-labelledby="audit-heading">
      <div className="section-heading"><h2 id="audit-heading">审计记录</h2>
        <button type="button" disabled={query.loading} onClick={query.reload}>刷新审计</button>
      </div>
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? <p>没有符合条件的审计记录。</p> : <div className="table-scroll" role="region" aria-label="审计记录表" tabIndex={0}><table className="data-table"><thead><tr><th scope="col">时间</th><th scope="col">操作者 / 动作</th><th scope="col">对象</th><th scope="col">结果与变更</th></tr></thead><tbody>
          {query.data.items.map(entry => <tr key={entry.id}><td>{formatTime(entry.created_at_us)}</td><td>{entry.actor_username || '系统'}<br /><code>{entry.action}</code><details><summary>操作者 ID</summary><code>{entry.actor_id || '无'}</code></details></td><td>{entry.object_type}<br /><code>{entry.object_id}</code></td><td><span className="state" data-tone={entry.result === 'success' ? 'success' : 'danger'}>{entry.result === 'success' ? '成功' : entry.result === 'denied' ? '拒绝' : '失败'}</span><details><summary>变更与请求标识</summary><pre>{JSON.stringify(entry.change, null, 2)}</pre><code>{entry.request_id}</code></details></td></tr>)}
        </tbody></table></div>}
        <Pagination offset={offset} count={query.data.items.length} pageSize={query.data.limit} hasMore={query.data.has_more} onPage={value => { params.set('offset', String(value)); onSearch(params.toString()) }} />
      </>}
    </section>
  </>
}
