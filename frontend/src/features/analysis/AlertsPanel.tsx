import { ResourceTable } from '../../shared/ui/ResourceTable'
import { decodeExactJSON } from '../../shared/api/client'
import { column } from '../../shared/ui/column'
import { Button, Empty } from 'antd'
import { FilterForm, datasetField } from '../../shared/ui/FilterPanel'
import { Icon } from '../../shared/ui/Icon'
import { AlertDelivery } from '../notifications/DeliverySummary'
import { DispositionPanel } from './DispositionPanel'
import type { Session } from '../../shared/api/session'
import { AlertExplanation } from './AlertExplanation'
import { EvidenceTimeline } from './EvidenceTimeline'
import { FindingSummary, Severity } from './FindingSummary'
import { jsonRequest, requestAPI, useAPI, formatTime, type Page } from '../../shared/api/business'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { alertStatus, severityNames, type Alert, type AlertSummary, type Evidence } from './types'

function formatGroup(values: unknown[]) {
  return values.map(value => typeof value === 'string' ? value : JSON.stringify(value)).join(' / ')
}

export function AlertsPanel({ session, search, onNavigate, go }: Navigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  params.delete('view')
  const canAct = session.permissions.includes('alerts.act')
  const mine = canAct && params.get('assignee_id') === session.user.id
  const query = useAPI<Page<AlertSummary> & { total: number }>('/alerts?' + params, { view: 'summary', retainOnRefresh: true, refreshAfterPurge: true, decode: decodeExactJSON })
  return <>
    <p className="page-description">按主机查看本页告警。{canAct ? '打开证据可核对触发原因、认领告警或记录处理结果。' : '打开证据可核对触发原因和处置历史。'}</p>
    <section className="panel" aria-labelledby="alerts-heading">
      <div className="section-heading"><h2 id="alerts-heading">站内告警</h2>
        {query.data && <span role="status" className="result-count">{mine ? '我负责的告警' : '符合条件的告警'}共 {query.data.total} 条</span>}
        <RefreshButton loading={query.loading} onClick={query.reload}>刷新告警</RefreshButton></div>
      <FilterForm path="/alerts" params={params} go={go} label="筛选告警"
        extra={canAct && <Button htmlType="submit" value="mine" aria-pressed={mine}>只看我负责的</Button>}
        adjust={(next, action) => {
          if (action !== 'mine') return
          if (mine) next.delete('assignee_id')
          else next.set('assignee_id', session.user.id)
        }} time fields={[
          { name: 'source_host', label: '来源主机', placeholder: '主机名关键词' },
          { name: 'severity', label: '严重性', options: severityNames },
          { name: 'status', label: '告警状态', options: { active: '待处置（含已认领）', ...alertStatus } },
          { name: 'src_ip', label: '证据来源 IP' }, { advanced: true, name: 'rule_id', label: '规则 ID' }, { advanced: true, name: 'task_id', label: '任务 ID' },
          datasetField, { advanced: true, name: 'assignee_id', label: '负责人 ID' },
        ]} />
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? query.data.total > 0
          ? <p>当前页为空，请返回第一页。</p>
          : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的告警。请同时核对输入、任务状态及解析诊断。" />
          : <AlertTable key={search} session={session} reload={query.reload} disabled={!!query.error || query.loading} alerts={query.data.items} onNavigate={onNavigate} returnTo={'/alerts' + (search ? '?' + search : '')} />}
        <PageControls page={query.data} onPage={offset => go(pageURL('/alerts', params, offset))} />
      </>}
    </section>
  </>
}

function AlertTable({ alerts, onNavigate, returnTo, session, reload, disabled }: {
  alerts: AlertSummary[]; onNavigate: Navigation['onNavigate']; returnTo: string
  session: Session; reload: () => void; disabled: boolean
}) {
  function evidenceLink(alert: AlertSummary) {
    const url = `/alerts/${alert.id}?back=${encodeURIComponent(returnTo)}`
    return <a href={url} onClick={event => onNavigate(event, url)}>查看告警证据</a>
  }

  return <ResourceTable label="告警列表" items={alerts} groupBy={item => item.source_host}
      describe={item => [item.source_host, item.rule_name || item.finding.rule_id, formatTime(item.finding.trigger_time_us)].join(' · ')} identify={alert => alert.id} reload={reload} disabled={disabled}
      actions={alert => <span className="wide-evidence">{evidenceLink(alert)}</span>}
      commands={session.permissions.includes('alerts.claim') ? [{
        label: '认领', impact: '将未分配的待处置告警分配给当前账号。',
        available: alert => alert.status === 'open' && !alert.assignee_id,
        run: (alert, key) => requestAPI('/alerts/' + alert.id + '/claim', jsonRequest('POST', { row_version: alert.row_version }, key), session.csrf_token),
      }] : []}
      columns={[
        { ...column('规则 / 严重性'), rowScope: 'row', render: (_, alert) => <>
          {alert.rule_name && <strong>{alert.rule_name}</strong>}
          <div className="actions"><Severity level={alert.finding.severity} />{alert.finding.rule_id} v{alert.finding.rule_version}</div>
          <div className="narrow-evidence">{evidenceLink(alert)}</div>
        </> },
        { ...column('状态 / 负责人'), render: (_, alert) => <>
          <span className="state" data-tone={alert.status === 'open' ? 'warning' : alert.status === 'closed' ? 'success' : undefined}>
            {alertStatus[alert.status] ?? alert.status}
          </span><br /><span className="muted">{alert.assignee_username || '未认领'}</span>
        </> },
        { ...column('分组'), render: (_, alert) => formatGroup(alert.finding.group_values) },
        { ...column('触发时间'), render: (_, alert) => formatTime(alert.finding.trigger_time_us) },
      ]} />
}

export function AlertDetail({ id, session, search, onNavigate, go }: Navigation & { id: string; session: Session; search: string }) {
  const query = useAPI<Alert>(`/alerts/${id}`, { decode: decodeExactJSON, retainOnRefresh: true, refreshAfterPurge: true })
  const current = query.data
  const params = new URLSearchParams(search)
  const evidenceParams = new URLSearchParams(params)
  evidenceParams.delete('back')
  const evidence = useAPI<Page<Evidence>>(`/alerts/${id}/evidence?${evidenceParams}`, { decode: decodeExactJSON, enabled: !!current })
  const finding = current?.finding
  return <>
    <QueryState {...query} retry={query.reload} />
    <div className="alert-detail">
      <div>
        {current && finding && <section className="panel" aria-labelledby="alert-detail-heading">
          <div className="section-heading">
            <h2 id="alert-detail-heading">命中信息 · {alertStatus[current.status] ?? current.status}</h2>
            <a className="disposition-link" href="#disposition-heading">告警处置与历史</a>
          </div>
          <FindingSummary finding={finding}><AlertExplanation finding={finding} onNavigate={onNavigate} /></FindingSummary>
          <AlertDelivery id={current.id} onNavigate={onNavigate} />
        </section>}
        <section className="panel" aria-labelledby="evidence-heading"><h2 id="evidence-heading">证据时间线</h2><QueryState {...evidence} retry={evidence.reload} />
          {evidence.data && <><EvidenceTimeline items={evidence.data.items.map(item => ({ ordinal: item.ordinal, isTrigger: item.event.event_id === finding?.trigger_event_id, stage_id: item.stage_id, ...item.event, username: item.event.user?.name }))} onNavigate={onNavigate} /><PageControls page={evidence.data} onPage={offset => go(pageURL('/alerts/' + id, params, offset))} /></>}
        </section>
      </div>
      {current && <DispositionPanel alert={current} session={session} loading={query.loading || !!query.error} onRefresh={query.reload} />}
    </div>
  </>
}

export function RecentAlerts({ onNavigate, search, session }: Pick<Navigation, 'onNavigate'> & { search: string; session: Session }) {
  const path = '/alerts?status=active'
  const query = useAPI<Page<AlertSummary>>(path + '&limit=3', { view: 'summary', pollWhen: () => true, decode: decodeExactJSON })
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
