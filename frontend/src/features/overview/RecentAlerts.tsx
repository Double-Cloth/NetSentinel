import type { Session } from '../../shared/api/session'
import { Icon } from '../../shared/ui/Icon'
import { QueryState } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { decodeExactJSON } from '../../shared/api/client'
import { Severity, formatGroup } from '../analysis/FindingSummary'
import type { AlertSummary } from '../analysis/types'

export function RecentAlerts({ onNavigate, search, session }: Pick<Navigation, 'onNavigate'> & { search: string; session: Session }) {
  const path = '/alerts?status=active'
  const query = useAPI<Page<AlertSummary>>(path + '&limit=3', { view: 'summary', decode: decodeExactJSON, refreshAfterPurge: true })
  return <section className="panel alerts-preview" aria-labelledby="recent-alerts-heading">
    <div className="section-heading"><h2 id="recent-alerts-heading">待处置告警</h2><a href={path} onClick={event => onNavigate(event, path)}>查看全部<Icon name="arrow" size={16} /></a></div>
    <QueryState {...query} retry={query.reload} />
    {query.data && (query.data.items.length === 0
      ? <div className="overview-empty"><Icon name="bell" size={26} /><strong>暂无待处置告警</strong>请同时核对来源与任务状态。</div>
      : <ul className="recent-list">{query.data.items.map(alert => {
        const url = `/alerts/${alert.id}?back=${encodeURIComponent(search ? '/?' + search : '/')}`
        const mine = session.permissions.includes('alerts.act') && session.user.id === alert.assignee_id
        const { severity, rule_id, rule_version, group_values, trigger_time_us } = alert.finding
        return <li key={alert.id}>
          <Severity level={severity} />
          <div className="alert-meta">
            <div className="alert-line">
              <strong>{alert.rule_name || rule_id} <small>v{rule_version}</small></strong>
              <span>{formatGroup(group_values)}</span>
              <span className={mine ? 'my-alert' : undefined}>{mine ? '我负责' : alert.assignee_username || '未认领'}</span>
            </div>
            <span className="timestamp">{alert.source_host && !group_values.includes(alert.source_host) && alert.source_host + ' · '}触发于 {formatTime(trigger_time_us)}</span>
          </div>
          <a href={url} aria-label={rule_id + ' v' + rule_version + ' · 查看证据'} onClick={event => onNavigate(event, url)}>查看证据<Icon name="right" size={15} /></a>
        </li>
      })}</ul>)}
  </section>
}
