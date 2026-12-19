import { actions, objects, AuditResult, type AuditEntry } from '../audit/audit'
import { formatTime, useAPI, type Page } from '../../shared/api/business'
import { QueryState, RefreshButton } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'

export function RecentAudit({ onNavigate }: Pick<Navigation, 'onNavigate'>) {
  const query = useAPI<Page<AuditEntry>>('/audit-logs?limit=3')
  return <section className="panel" aria-labelledby="recent-audit-heading">
    <div className="section-heading">
      <h2 id="recent-audit-heading">最近审计记录</h2>
      <RefreshButton loading={query.loading} onClick={query.reload}>刷新审计</RefreshButton>
    </div>
    <QueryState {...query} retry={query.reload} />
    {query.data && (query.data.items.length === 0 ? <p className="muted">暂无审计记录。</p> :
      <ul className="recent-list audit-preview">{query.data.items.map(entry => {
        const actor = entry.actor_username || '系统'
        const action = actions[entry.action] ?? entry.action
        const params = new URLSearchParams({ action: entry.action })
        if (entry.object_type) params.set('object_type', entry.object_type)
        if (entry.object_id) params.set('object_id', entry.object_id)
        const target = '/audit?' + params
        return <li key={entry.id}>
          <div>
            <strong>{actor}</strong> · {action}
            <div className="timestamp">{objects[entry.object_type] ?? entry.object_type} · {formatTime(entry.created_at_us)}</div>
          </div>
          <AuditResult result={entry.result} />
          <a aria-label={`${actor} · ${action} · 查看相关记录`} href={target} onClick={event => onNavigate(event, target)}>查看相关记录</a>
        </li>
      })}</ul>)}
  </section>
}
