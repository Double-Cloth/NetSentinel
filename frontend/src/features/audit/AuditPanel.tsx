import { ResourceTable } from '../../shared/ui/ResourceTable'
import { Empty } from 'antd'
import { DetailDialog } from '../../shared/ui/DetailDialog'
import { column } from '../../shared/ui/column'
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
        {query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的审计记录。" /> : <ResourceTable key={search} label="审计记录表" items={query.data.items} identify={entry => entry.id}
            groupBy={entry => formatTime(entry.created_at_us).slice(0, 10)} groupMode="date"
            columns={[
              { ...column('时间（UTC）'), width: 160,
                render: (_, entry) => {
                  const time = formatTime(entry.created_at_us)
                  return <time title={time}>{time === '—' ? time : time.slice(11, -4)}</time>
                } },
              { ...column('操作者 / 动作'), render: (_, entry) => <>
                <strong>{entry.actor_username || '系统'}</strong><br />{actions[entry.action] ?? entry.action}
              </> },
              { ...column('对象'), render: (_, entry) => objects[entry.object_type] ?? entry.object_type },
              { ...column('结果与变更'), render: (_, entry) => <div className="actions">
                <AuditResult result={entry.result} />
                <DetailDialog label="查看详情" title={'审计详情 · ' + (actions[entry.action] ?? entry.action)}>
                  <AuditDetail entry={entry} />
                </DetailDialog>
              </div> },
            ]} />}
        <PageControls page={query.data} onPage={value => go(pageURL('/audit', params, value))} />
      </>}
    </section>
  </>
}

function AuditDetail({ entry }: { entry: AuditEntry }) {
  return <>
    <dl className="audit-fields">
      <dt>时间</dt><dd>{formatTime(entry.created_at_us)}</dd>
      <dt>结果</dt><dd><AuditResult result={entry.result} /></dd>
      <dt>操作者</dt><dd>{entry.actor_username || '系统'}</dd>
      <dt>操作者 ID</dt><dd><code>{entry.actor_id || '无'}</code></dd>
      <dt>对象</dt><dd>{objects[entry.object_type] ?? entry.object_type}</dd>
      <dt>对象 ID</dt><dd><code>{entry.object_id || '无'}</code></dd>
      <dt>动作</dt><dd><code>{entry.action}</code></dd>
      <dt>请求标识</dt><dd><code>{entry.request_id || '无'}</code></dd>
    </dl>
    <h3>变更内容</h3>
    <pre>{JSON.stringify(entry.change, null, 2) ?? '无'}</pre>
  </>
}
