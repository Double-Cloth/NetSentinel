import { FilterPanel } from '../../shared/ui/FilterPanel'
import { Icon } from '../../shared/ui/Icon'
import { useEffect, useState } from 'react'
import { AlertDelivery } from '../notifications/DeliverySummary'
import { settingsPath } from '../notifications/delivery'
import { DispositionPanel } from './DispositionPanel'
import type { Session } from '../../shared/api/session'
import { EvidenceTimeline } from './EvidenceTimeline'
import { FindingSummary, Severity } from './FindingSummary'
import { decodeRuleJSON } from './ruleSpec'
import { useAPI, filterParams, datetimeValue, formatTime, type Page } from '../../shared/api/business'
import { Pagination, QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { alertStatus, severityNames, type Alert, type AlertSummary, type Evidence } from './types'

export function AlertsPanel({ session, search, onNavigate, go }: DatasetNavigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  params.delete('view')
  const query = useAPI<Page<AlertSummary> & { total: number }>('/alerts?' + params, { view: 'summary', decode: decodeRuleJSON })
  return <>
    <p className="page-description">查看命中证据、处置历史与飞书通知。没有告警不代表没有风险。</p>
    <FilterPanel params={params}><form key={search} className="filter-form" method="get" action="/alerts" aria-label="筛选告警" onSubmit={event => { event.preventDefault(); go(`/alerts?${filterParams(event.currentTarget)}`) }}>
      <input type="hidden" name="dataset_id" value={params.get('dataset_id') ?? ''} />
      <input type="hidden" name="assignee_id" value={params.get('assignee_id') ?? ''} />
      <div className="filter-fields">
        <div className="field"><label htmlFor="alert-rule">规则 ID</label><input id="alert-rule" name="rule_id" defaultValue={params.get('rule_id') ?? ''} /></div>
        <div className="field"><label htmlFor="alert-severity">严重性</label><select id="alert-severity" name="severity" defaultValue={params.get('severity') ?? ''}><option value="">全部严重性</option>{Object.entries(severityNames).map(([value, label]) => <option value={value} key={value}>{label}</option>)}</select></div>
        <div className="field"><label htmlFor="alert-status">告警状态</label><select id="alert-status" name="status" defaultValue={params.get('status') ?? ''}><option value="">全部状态</option><option value="active">待处置（含已认领）</option>{Object.entries(alertStatus).map(([value, label]) => <option value={value} key={value}>{label}</option>)}</select></div>
        <div className="field"><label htmlFor="alert-ip">证据来源 IP</label><input id="alert-ip" name="src_ip" defaultValue={params.get('src_ip') ?? ''} /></div>
        <div className="field"><label htmlFor="alert-task">任务 ID</label><input id="alert-task" name="task_id" defaultValue={params.get('task_id') ?? ''} /></div>
      </div>
      <div className="field field-time"><label htmlFor="alert-from">起始时间（UTC）</label><input id="alert-from" name="from_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('from_us'))} /></div>
      <div className="field field-time"><label htmlFor="alert-to">结束时间（UTC）</label><input id="alert-to" name="to_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('to_us'))} /></div>
      <button type="submit">筛选告警</button><button type="button" onClick={() => { params.set('assignee_id', session.user.id); params.delete('offset'); go(`/alerts?${params}`) }}>只看我负责的</button><button type="button" onClick={() => go('/alerts')}>清除筛选</button>
    </form></FilterPanel>
    <section className="panel" aria-labelledby="alerts-heading"><div className="section-heading"><h2 id="alerts-heading">站内告警</h2><button type="button" disabled={query.loading} onClick={query.reload}>刷新告警</button></div><QueryState {...query} retry={query.reload} />
      {query.data && <>
        <p role="status">符合条件的告警共 {query.data.total} 条</p>
        {query.data.items.length === 0 ? query.data.total > 0
          ? <button type="button" onClick={() => { params.delete('offset'); go(`/alerts?${params}`) }}>当前页为空，返回第一页</button>
          : <p>没有符合条件的告警。请同时核对输入、任务状态及解析诊断。</p>
          : <AlertTable alerts={query.data.items} onNavigate={onNavigate} returnTo={'/alerts' + (search ? '?' + search : '')} />}
        <Pagination offset={query.data.offset} pageSize={query.data.limit} count={query.data.items.length} hasMore={query.data.has_more} onPage={offset => { params.set('offset', String(offset)); go(`/alerts?${params}`) }} />
      </>}
    </section>
  </>
}

function AlertTable({ alerts, onNavigate, returnTo = '/alerts' }: { alerts: AlertSummary[]; onNavigate: DatasetNavigation['onNavigate']; returnTo?: string }) {
  return <div className="table-scroll" role="region" aria-label="告警列表" tabIndex={0}>
    <table className="data-table responsive-table">
      <thead><tr><th scope="col">规则 / 严重性</th><th scope="col">状态 / 负责人</th><th scope="col">分组</th><th scope="col">触发时间</th><th scope="col" className="wide-evidence">证据</th></tr></thead>
      <tbody>{alerts.map(alert => {
        const url = `/alerts/${alert.id}?back=${encodeURIComponent(returnTo)}`
        const link = <a href={url} onClick={event => onNavigate(event, url)}>查看告警证据</a>
        return <tr key={alert.id}>
          <th scope="row" data-label="规则 / 严重性">
            <div className="actions"><Severity level={alert.finding.severity} />{alert.finding.rule_id} v{alert.finding.rule_version}</div>
            <div className="narrow-evidence">{link}</div>
          </th>
          <td data-label="状态 / 负责人"><strong>{alertStatus[alert.status]}</strong><br /><span className="muted">{alert.assignee_username || '未认领'}</span></td>
          <td data-label="分组">{alert.finding.group_values.map(String).join(' / ')}</td>
          <td data-label="触发时间">{formatTime(alert.finding.trigger_time_us)}</td>
          <td data-label="证据" className="wide-evidence">{link}</td>
        </tr>
      })}</tbody>
    </table>
  </div>
}

export function AlertDetail({ id, session, search, onNavigate, go }: DatasetNavigation & { id: string; session: Session; search: string }) {
  const query = useAPI<Alert>(`/alerts/${id}`, { decode: decodeRuleJSON })
  const [retained, setRetained] = useState<Alert>()
  useEffect(() => { if (query.data) setRetained(query.data) }, [query.data])
  const current = query.data ?? retained
  const params = new URLSearchParams(search)
  const returnTo = params.get('back') ?? '/alerts'
  const back = /^\/(?:alerts|settings\/notifications)?(?:\?[^#]*)?$/.test(returnTo) ? returnTo : '/alerts'
  const evidenceParams = new URLSearchParams(params)
  evidenceParams.delete('back')
  const evidence = useAPI<Page<Evidence>>(`/alerts/${id}/evidence?${evidenceParams}`)
  const finding = current?.finding
  return <>
    <a className="back-link" href={back} onClick={event => onNavigate(event, back)}><Icon name="arrow" size={16} />{back.startsWith(settingsPath) ? '返回投递记录' : back.startsWith('/alerts') ? '返回告警列表' : '返回工作台'}</a><QueryState {...query} retry={query.reload} />
    <div className="alert-detail">
      <div>
        {current && finding && <section className="panel" aria-labelledby="alert-detail-heading">
          <div className="section-heading">
            <h2 id="alert-detail-heading">命中信息 · {alertStatus[current.status]}</h2>
            <a className="disposition-link" href="#disposition-heading">告警处置与历史</a>
          </div>
          <FindingSummary finding={finding} />
          <AlertDelivery id={current.id} onNavigate={onNavigate} />
        </section>}
        <section className="panel" aria-labelledby="evidence-heading"><h2 id="evidence-heading">证据时间线</h2><QueryState {...evidence} retry={evidence.reload} />
          {evidence.data && <><EvidenceTimeline items={evidence.data.items.map(item => ({ ordinal: item.ordinal, stage_id: item.stage_id, ...item.event, username: item.event.user?.name }))} onNavigate={onNavigate} /><Pagination offset={evidence.data.offset} pageSize={evidence.data.limit} count={evidence.data.items.length} hasMore={evidence.data.has_more} onPage={offset => { const next = new URLSearchParams(params); next.set('limit', String(evidence.data!.limit)); next.set('offset', String(offset)); go(`/alerts/${id}?${next}`) }} /></>}
        </section>
      </div>
      {current && <DispositionPanel alert={current} session={session} loading={query.loading || !!query.error} onRefresh={query.reload} />}
    </div>
  </>
}

export function RecentAlerts({ onNavigate, search }: Pick<DatasetNavigation, 'onNavigate'> & { search: string }) {
  const path = '/alerts?status=active'
  const query = useAPI<Page<AlertSummary>>(path + '&limit=3', { view: 'summary', pollWhen: () => true, decode: decodeRuleJSON })
  return <section className="panel alerts-preview" aria-labelledby="recent-alerts-heading">
    <div className="section-heading"><h2 id="recent-alerts-heading">待处置告警</h2><a href={path} onClick={event => onNavigate(event, path)}>查看全部<Icon name="arrow" size={16} /></a></div>
    <QueryState loading={query.loading && !query.data} error={query.error} retry={query.reload} />
    {query.data && (query.data.items.length === 0
      ? <div className="overview-empty"><Icon name="bell" size={26} /><strong>暂无待处置告警</strong>请同时核对来源与任务状态。</div>
      : <ul className="recent-list">{query.data.items.map(alert => {
        const url = `/alerts/${alert.id}?back=${encodeURIComponent(search ? '/?' + search : '/')}`
        const { severity, rule_id, rule_version, group_values, trigger_time_us } = alert.finding
        return <li key={alert.id}>
          <Severity level={severity} />
          <div className="alert-meta">
            <div className="alert-line">
              <strong>{rule_id} <small>v{rule_version}</small></strong>
              <span>{group_values.map(String).join(' / ')}</span>
              <span>{alert.assignee_username || '未认领'}</span>
            </div>
            <span className="timestamp">触发于 {formatTime(trigger_time_us)}</span>
          </div>
          <a href={url} aria-label={rule_id + ' v' + rule_version + ' · 查看证据'} onClick={event => onNavigate(event, url)}>查看证据<Icon name="right" size={15} /></a>
        </li>
      })}</ul>)}
  </section>
}
