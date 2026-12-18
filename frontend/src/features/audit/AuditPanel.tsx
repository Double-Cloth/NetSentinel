import { Button, Empty, Input, Table } from 'antd'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { FilterPanel, TimeRange } from '../../shared/ui/FilterPanel'
import type { FormEvent } from 'react'
import { useAPI, formatTime, filterParams, type Page } from '../../shared/api/business'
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
        <div className="field"><label htmlFor="audit-actor">操作者 ID</label><Input id="audit-actor" name="actor_id" defaultValue={params.get('actor_id') ?? ''} /></div>
        <div className="field"><label htmlFor="audit-action">动作</label><Input id="audit-action" name="action" defaultValue={params.get('action') ?? ''} placeholder="例如 users.create" /></div>
        <div className="field"><label htmlFor="audit-object">对象 ID</label><Input id="audit-object" name="object_id" defaultValue={params.get('object_id') ?? ''} /></div>
        <div className="field"><label htmlFor="audit-object-type">对象类型</label><Input id="audit-object-type" name="object_type" defaultValue={params.get('object_type') ?? ''} /></div>
      </div>
      <TimeRange prefix="audit" params={params} />
      <Button htmlType="submit" type="primary">筛选审计</Button><Button htmlType="reset" onClick={() => onSearch('')}>清除筛选</Button>
    </form></FilterPanel>
    <section className="panel" aria-labelledby="audit-heading">
      <div className="section-heading"><h2 id="audit-heading">审计记录</h2>
        <Button loading={query.loading} onClick={query.reload}>刷新审计</Button>
      </div>
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的审计记录。" /> : <div className="table-scroll" role="region" aria-label="审计记录表" tabIndex={0}>
          <Table className="data-table" pagination={false} rowKey="id" dataSource={query.data.items}
            columns={[
              { title: '时间', key: '时间',
                render: (_, entry) => formatTime(entry.created_at_us) },
              { title: '操作者 / 动作', key: '操作者 / 动作',
                render: (_, entry) => <>{entry.actor_username || '系统'}<br /><code>{entry.action}</code><details><summary>操作者 ID</summary><code>{entry.actor_id || '无'}</code></details></> },
              { title: '对象', key: '对象',
                render: (_, entry) => <>{entry.object_type}<br /><code>{entry.object_id}</code></> },
              { title: '结果与变更', key: '结果与变更',
                render: (_, entry) => <><span className="state" data-tone={entry.result === 'success' ? 'success' : 'danger'}>{entry.result === 'success' ? '成功' : entry.result === 'denied' ? '拒绝' : '失败'}</span><JSONDetails title="变更与请求标识" value={entry.change}><code>{entry.request_id}</code></JSONDetails></> },
            ]} /></div>}
        <Pagination offset={offset} count={query.data.items.length} pageSize={query.data.limit} hasMore={query.data.has_more} onPage={value => { params.set('offset', String(value)); onSearch(params.toString()) }} />
      </>}
    </section>
  </>
}
