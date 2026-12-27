import { ResourceTable } from '../../shared/ui/ResourceTable'
import { AlertGroup, AlertTriggerTime } from './AlertListContext'
import { decodeExactJSON } from '../../shared/api/client'
import { column } from '../../shared/ui/column'
import { Button, Empty } from 'antd'
import { FilterForm, datasetField } from '../../shared/ui/FilterPanel'
import { AlertDelivery } from '../notifications/DeliverySummary'
import { useRef } from 'react'
import { InvestigationPanel } from './InvestigationPanel'
import { DispositionPanel, type CommentForm } from './DispositionPanel'
import { roleNames, type Session } from '../../shared/api/session'
import { EvidenceTimeline } from './EvidenceTimeline'
import { AlertFinding, Severity } from './FindingSummary'
import { jsonRequest, requestAPI, useAPI, formatTime, type Page } from '../../shared/api/business'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { pageURL, withSearch, type Navigation } from '../../shared/ui/navigation'
import { alertStatus, severityNames, type Alert, type AlertSummary, type Evidence } from './types'

const myStatuses = { '': '全部', acknowledged: '待跟进', closed: '已关闭', false_positive: '误报' }
const statusTones: Record<string, string> = { open: 'warning', closed: 'success' }

export function AlertsPanel({ session, search, onNavigate, go, personal = false }: Navigation & { session: Session; search: string; personal?: boolean }) {
  const path = personal ? '/me' : '/alerts'
  const params = new URLSearchParams(search)
  params.delete('view')
  // 负责人只从当前会话取得，不写入个人页的地址、可移除条件或返回链接。
  const request = new URLSearchParams(params)
  if (!request.has('limit')) request.set('limit', '25')
  if (personal) request.set('assignee_id', session.user.id)
  const status = personal ? params.get('status') : null
  const filters = new URLSearchParams(params)
  if (personal) filters.delete('status')
  const canAct = session.permissions.includes('alerts.act')
  const mine = canAct && params.get('assignee_id') === session.user.id
  const query = useAPI<Page<AlertSummary> & { total: number }>('/alerts?' + request, { view: 'summary', refreshAfterPurge: true, decode: decodeExactJSON })
  const filtered = Array.from(params.keys()).some(key => !['limit', 'offset'].includes(key))
  function applyFilters(target: string) {
    go(status ? target + (target.includes('?') ? '&' : '?') + 'status=' + encodeURIComponent(status) : target)
  }
  return <>
    {personal
      ? <p className="page-description"><strong>{session.user.username}</strong> · {roleNames[session.user.role]}</p>
      : <p className="page-description">按主机查看本页告警。{canAct ? '打开证据可核对触发原因、认领告警或记录处理结果。' : '打开证据可核对触发原因和处置历史。'}</p>}
    <section className="panel" aria-labelledby="alerts-heading">
      <div className="section-heading"><h2 id="alerts-heading" tabIndex={-1}>{personal ? '我负责的告警' : '站内告警'}</h2>
        {query.data && <span role="status" className="result-count">{personal ? '' : mine ? '我负责的告警' : '符合条件的告警'}共 {query.data.total} 条</span>}
        <RefreshButton loading={query.loading} onClick={query.reload}>刷新告警</RefreshButton></div>
      <FilterForm path={path} params={filters} go={applyFilters} label="筛选告警"
        extra={!personal && canAct && <Button htmlType="submit" value="mine" aria-pressed={mine}>只看我负责的</Button>}
        adjust={(next, action) => {
          if (action !== 'mine') return
          if (mine) next.delete('assignee_id')
          else next.set('assignee_id', session.user.id)
        }} time fields={[
          { name: 'source_host', label: '来源主机', placeholder: '主机名关键词' },
          { name: 'severity', label: '严重性', options: severityNames },
          ...(personal ? [] : [{ name: 'status', label: '告警状态', options: { active: '待处置（含已认领）', ...alertStatus } }]),
          { name: 'src_ip', label: '证据来源 IP' }, { advanced: true, name: 'rule_id', label: '规则 ID' }, { advanced: true, name: 'task_id', label: '任务 ID' },
          datasetField, ...(personal ? [] : [{ advanced: true, name: 'assignee_id', label: '负责人 ID' }]),
        ]} />
      {personal && <nav className="view-links my-alert-status" aria-label="我的告警状态">
        {Object.entries(myStatuses).map(([value, label]) => {
          const next = new URLSearchParams(filters)
          next.delete('offset')
          if (value) next.set('status', value)
          const href = withSearch(path, next)
          return <a key={value} href={href} aria-current={value === (status ?? '') ? 'page' : undefined}
            onClick={event => onNavigate(event, href)}>{label}</a>
        })}
      </nav>}
      <QueryState {...query} />
      {query.data && <>
        {query.data.items.length
          ? <AlertTable key={search} personal={personal} session={session} reload={query.reload} disabled={!!query.error || query.loading}
              alerts={query.data.items} onNavigate={onNavigate} returnTo={path + (search ? '?' + search : '')} />
          : query.data.total > 0 ? <p>当前页为空，请返回第一页。</p>
          : <EmptyAlerts personal={personal} filtered={filtered} canClaim={session.permissions.includes('alerts.claim')} onNavigate={onNavigate} />}
        <PageControls page={query.data} onPage={offset => go(pageURL(path, params, offset))} />
      </>}
    </section>
  </>
}

function EmptyAlerts({ personal, filtered, canClaim, onNavigate }: Pick<Navigation, 'onNavigate'> & {
  personal: boolean; filtered: boolean; canClaim: boolean
}) {
  if (!personal) return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的告警。请同时核对输入、任务状态及解析诊断。" />
  const href = filtered ? '/me' : '/alerts?status=open'
  return <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={filtered ? '没有符合当前条件的告警。' : '暂无由你负责的告警。'}>
    {(filtered || canClaim) && <a href={href} onClick={event => onNavigate(event, href)}>{filtered ? '查看我的全部告警' : '查看待认领告警'}</a>}
  </Empty>
}

function AlertTable({ alerts, onNavigate, returnTo, session, reload, disabled, personal }: {
  alerts: AlertSummary[]; onNavigate: Navigation['onNavigate']; returnTo: string
  session: Session; reload: () => void; disabled: boolean; personal: boolean
}) {
  function evidenceLink(alert: AlertSummary) {
    const url = `/alerts/${alert.id}?back=${encodeURIComponent(returnTo)}`
    return <a href={url} onClick={event => onNavigate(event, url)}>查看告警证据</a>
  }

  return <ResourceTable label="告警列表" items={alerts} groupBy={item => item.source_host} selectable={!personal}
      describe={item => [item.source_host, item.rule_name || item.finding.rule_id, formatTime(item.finding.trigger_time_us)].join(' · ')} identify={alert => alert.id} reload={reload} disabled={disabled}
      actions={alert => <span className="wide-evidence">{evidenceLink(alert)}</span>}
      commands={!personal && session.permissions.includes('alerts.claim') ? [{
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
        { ...column(personal ? '状态' : '状态 / 负责人'), width: personal ? '12%' : undefined, render: (_, alert) => <>
          <span className="state" data-tone={personal && alert.status === 'acknowledged' ? 'active' : statusTones[alert.status]}>
            {alertStatus[alert.status] ?? alert.status}
          </span>{!personal && <><br /><span className="muted">{alert.assignee_username || '未认领'}</span></>}
        </> },
        { ...column('分组'), render: (_, alert) => <AlertGroup values={alert.finding.group_values} /> },
        { ...column('触发时间'), render: (_, alert) => <AlertTriggerTime value={alert.finding.trigger_time_us} /> },
      ]} />
}

export function AlertDetail({ id, session, search, onNavigate, go }: Navigation & { id: string; session: Session; search: string }) {
  const query = useAPI<Alert>(`/alerts/${id}`, { decode: decodeExactJSON, refreshAfterPurge: true })
  const form = useRef<CommentForm>(null)
  const current = query.data
  const params = new URLSearchParams(search)
  const evidenceParams = new URLSearchParams(params)
  evidenceParams.delete('back')
  const evidence = useAPI<Page<Evidence>>(`/alerts/${id}/evidence?${evidenceParams}`, { decode: decodeExactJSON, enabled: !!current })
  const finding = current?.finding
  return <>
    <QueryState {...query} />
    <div className="alert-detail">
      <div>
        {current && finding && <section className="panel" aria-labelledby="alert-detail-heading">
          <div className="section-heading">
            <h2 id="alert-detail-heading">命中信息 · {alertStatus[current.status] ?? current.status}</h2>
            <a className="disposition-link" href="#disposition-heading">告警处置与历史</a>
          </div>
          <AlertFinding finding={finding} onNavigate={onNavigate} />
          <AlertDelivery id={current.id} onNavigate={onNavigate} />
        </section>}
        {current && <InvestigationPanel key={session.user.id + ':' + id} alert={current} session={session} onNavigate={onNavigate}
          fill={draft => form.current?.fill(draft) ?? false} />}
        <section className="panel" aria-labelledby="evidence-heading"><h2 id="evidence-heading">证据时间线</h2><QueryState {...evidence} />
          {evidence.data && <><EvidenceTimeline items={evidence.data.items.map(item => ({ ordinal: item.ordinal, isTrigger: item.event.event_id === finding?.trigger_event_id, stage_id: item.stage_id, ...item.event, username: item.event.user?.name }))} onNavigate={onNavigate} /><PageControls page={evidence.data} onPage={offset => go(pageURL('/alerts/' + id, params, offset))} /></>}
        </section>
      </div>
      {current && <DispositionPanel key={session.user.id + ':' + id} ref={form} alert={current} session={session} loading={query.loading} readError={!!query.error} readRevision={query.readRevision} onRefresh={query.reload} />}
    </div>
  </>
}
