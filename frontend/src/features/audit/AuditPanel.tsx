import { ResourceTable } from '../../shared/ui/ResourceTable'
import { Empty } from 'antd'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { actions, objects, AuditResult, type AuditEntry } from './audit'

export function AuditPanel({ search, go }: { search: string } & Pick<Navigation, 'go'>) {
  const params = new URLSearchParams(search)
  const query = useAPI<Page<AuditEntry>>(`/audit-logs?${params.toString()}`)
  return <>
    <p className="page-description">审计记录按创建日期（UTC）从新到旧排列。可按操作者、动作或对象筛选。</p>
    <section className="panel" aria-labelledby="audit-heading">
      <div className="section-heading"><h2 id="audit-heading">审计记录</h2>
        <RefreshButton loading={query.loading} onClick={query.reload}>刷新审计</RefreshButton>
      </div>
      <FilterForm path="/audit" params={params} go={go} label="筛选审计" time fields={[
        { name: 'actor_id', label: '操作者 ID' }, { name: 'action', label: '动作', placeholder: '例如 users.create' },
        { name: 'object_id', label: '对象 ID' }, { name: 'object_type', label: '对象类型' },
      ]} />
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的审计记录。" /> : <ResourceTable key={search} label="审计记录表" responsive={false} items={query.data.items} identify={entry => entry.id}
            groupBy={entry => formatTime(entry.created_at_us).slice(0, 10)} groupMode="date"
            columns={[
              { title: '时间（UTC）', key: '时间', width: 154,
                render: (_, entry) => {
                  const time = formatTime(entry.created_at_us)
                  return <time title={time}>{time === '—' ? time : time.slice(11, -4)}</time>
                } },
              { title: '操作者 / 动作', key: '操作者 / 动作',
                render: (_, entry) => <><strong>{entry.actor_username || '系统'}</strong><br />{actions[entry.action] ?? entry.action}<details><summary>操作者 ID</summary><code>{entry.actor_id || '无'}</code></details></> },
              { title: '对象', key: '对象',
                render: (_, entry) => <>{objects[entry.object_type] ?? entry.object_type}<details><summary>查看标识</summary><code>{entry.object_id}</code></details></> },
              { title: '结果与变更', key: '结果与变更',
                render: (_, entry) => <><AuditResult result={entry.result} /><JSONDetails title="变更与请求标识" value={entry.change}><code>{entry.action} · {entry.request_id}</code></JSONDetails></> },
            ]} />}
        <PageControls page={query.data} onPage={value => go(pageURL('/audit', params, value))} />
      </>}
    </section>
  </>
}
