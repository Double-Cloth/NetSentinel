import { ResourceTable } from '../../shared/ui/ResourceTable'
import { Empty } from 'antd'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'

interface AuditEntry { id: string; actor_id: string; actor_username: string; action: string; object_type: string; object_id: string; request_id: string; change: unknown; result: string; created_at_us: number }

export function AuditPanel({ search, go }: { search: string } & Pick<Navigation, 'go'>) {
  const params = new URLSearchParams(search)
  const query = useAPI<Page<AuditEntry>>(`/audit-logs?${params.toString()}`)
  return <>
    <p className="page-description">按操作者、动作或对象查询审计记录。时间均为 UTC，变更摘要不含密码和会话凭据。</p>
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
            columns={[
              { title: '时间', key: '时间',
                render: (_, entry) => formatTime(entry.created_at_us) },
              { title: '操作者 / 动作', key: '操作者 / 动作',
                render: (_, entry) => <>{entry.actor_username || '系统'}<br /><code>{entry.action}</code><details><summary>操作者 ID</summary><code>{entry.actor_id || '无'}</code></details></> },
              { title: '对象', key: '对象',
                render: (_, entry) => <>{entry.object_type}<br /><code>{entry.object_id}</code></> },
              { title: '结果与变更', key: '结果与变更',
                render: (_, entry) => <><span className="state" data-tone={entry.result === 'success' ? 'success' : 'danger'}>{entry.result === 'success' ? '成功' : entry.result === 'denied' ? '拒绝' : '失败'}</span><JSONDetails title="变更与请求标识" value={entry.change}><code>{entry.request_id}</code></JSONDetails></> },
            ]} />}
        <PageControls page={query.data} onPage={value => go(pageURL('/audit', params, value))} />
      </>}
    </section>
  </>
}
