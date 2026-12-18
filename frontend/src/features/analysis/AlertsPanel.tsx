import { column } from '../../shared/ui/column'
import { Button, Empty, Input, Table } from 'antd'
import { FilterSelect } from '../../shared/ui/FilterSelect'
import { FilterPanel, TimeRange } from '../../shared/ui/FilterPanel'
import { Icon } from '../../shared/ui/Icon'
import type { FormEvent } from 'react'
import { AlertDelivery } from '../notifications/DeliverySummary'
import { DispositionPanel } from './DispositionPanel'
import type { Session } from '../../shared/api/session'
import { AlertExplanation } from './AlertExplanation'
import { EvidenceTimeline } from './EvidenceTimeline'
import { FindingSummary, Severity } from './FindingSummary'
import { decodeRuleJSON } from './ruleSpec'
import { useAPI, filterParams, formatTime, type Page } from '../../shared/api/business'
import { Pagination, QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { alertStatus, severityNames, type Alert, type AlertSummary, type Evidence } from './types'

export function AlertsPanel({ session, search, onNavigate, go }: DatasetNavigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  params.delete('view')
  const mine = params.get('assignee_id') === session.user.id
  function filter(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const next = filterParams(event.currentTarget)
    const button = (event.nativeEvent as SubmitEvent).submitter
    if (button instanceof HTMLButtonElement && button.value === 'mine') {
      if (mine) next.delete('assignee_id')
      else next.set('assignee_id', session.user.id)
    }
    go('/alerts' + (next.size ? '?' + next : ''))
  }
  const query = useAPI<Page<AlertSummary> & { total: number }>('/alerts?' + params, { view: 'summary', decode: decodeRuleJSON })
  return <>
    <p className="page-description">查看命中证据、处置历史与飞书通知。没有告警不代表没有风险。</p>
    <FilterPanel params={params}><form key={search} className="filter-form" method="get" action="/alerts" aria-label="筛选告警" onSubmit={filter}>
      <input type="hidden" name="dataset_id" value={params.get('dataset_id') ?? ''} />
      <input type="hidden" name="assignee_id" value={params.get('assignee_id') ?? ''} />
      <div className="filter-fields">
        <div className="field"><label htmlFor="alert-rule">规则 ID</label><Input id="alert-rule" name="rule_id" defaultValue={params.get('rule_id') ?? ''} /></div>
        <div className="field"><label htmlFor="alert-severity">严重性</label><FilterSelect id="alert-severity" name="severity" defaultValue={params.get('severity') ?? ''}
          options={[{ value: '', label: '全部严重性' }, ...Object.entries(severityNames).map(([value, label]) => ({ value, label }))]} /></div>
        <div className="field"><label htmlFor="alert-status">告警状态</label><FilterSelect id="alert-status" name="status" defaultValue={params.get('status') ?? ''}
          options={[{ value: '', label: '全部状态' }, { value: 'active', label: '待处置（含已认领）' }, ...Object.entries(alertStatus).map(([value, label]) => ({ value, label }))]} /></div>
        <div className="field"><label htmlFor="alert-ip">证据来源 IP</label><Input id="alert-ip" name="src_ip" defaultValue={params.get('src_ip') ?? ''} /></div>
        <div className="field"><label htmlFor="alert-task">任务 ID</label><Input id="alert-task" name="task_id" defaultValue={params.get('task_id') ?? ''} /></div>
      </div>
      <TimeRange prefix="alert" params={params} />
      <Button htmlType="submit" type="primary">筛选告警</Button>
      <Button htmlType="submit" type={mine ? 'primary' : 'default'} value="mine" aria-pressed={mine}>只看我负责的</Button>
      <Button htmlType="reset" onClick={() => go('/alerts')}>清除筛选</Button>
    </form></FilterPanel>
    <section className="panel" aria-labelledby="alerts-heading"><div className="section-heading"><h2 id="alerts-heading">站内告警</h2><Button loading={query.loading} onClick={query.reload}>刷新告警</Button></div><QueryState {...query} retry={query.reload} />
      {query.data && <>
        <p role="status">{mine ? '我负责的告警' : '符合条件的告警'}共 {query.data.total} 条
          {params.has('dataset_id') && <> · 数据集 <code>{params.get('dataset_id')}</code></>}
        </p>
        {query.data.items.length === 0 ? query.data.total > 0
          ? <Button onClick={() => { params.delete('offset'); go(`/alerts?${params}`) }}>当前页为空，返回第一页</Button>
          : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的告警。请同时核对输入、任务状态及解析诊断。" />
          : <AlertTable alerts={query.data.items} onNavigate={onNavigate} returnTo={'/alerts' + (search ? '?' + search : '')} />}
        <Pagination offset={query.data.offset} pageSize={query.data.limit} count={query.data.items.length} hasMore={query.data.has_more} onPage={offset => { params.set('offset', String(offset)); go(`/alerts?${params}`) }} />
      </>}
    </section>
  </>
}

function AlertTable({ alerts, onNavigate, returnTo = '/alerts' }: { alerts: AlertSummary[]; onNavigate: DatasetNavigation['onNavigate']; returnTo?: string }) {
  function evidenceLink(alert: AlertSummary) {
    const url = `/alerts/${alert.id}?back=${encodeURIComponent(returnTo)}`
    return <a href={url} onClick={event => onNavigate(event, url)}>查看告警证据</a>
  }

  return <div className="table-scroll" role="region" aria-label="告警列表" tabIndex={0}>
    <Table className="data-table responsive-table" pagination={false} rowKey="id" dataSource={alerts}
      columns={[
        { ...column('规则 / 严重性'), rowScope: 'row', render: (_, alert) => <>
          <div className="actions"><Severity level={alert.finding.severity} />{alert.finding.rule_id} v{alert.finding.rule_version}</div>
          <div className="narrow-evidence">{evidenceLink(alert)}</div>
        </> },
        { ...column('状态 / 负责人'), render: (_, alert) => <>
          <strong>{alertStatus[alert.status]}</strong><br /><span className="muted">{alert.assignee_username || '未认领'}</span>
        </> },
        { ...column('分组'), render: (_, alert) => alert.finding.group_values.map(String).join(' / ') },
        { ...column('触发时间'), render: (_, alert) => formatTime(alert.finding.trigger_time_us) },
        { title: '证据', key: 'evidence', className: 'wide-evidence', render: (_, alert) => evidenceLink(alert) },
      ]} />
  </div>
}

export function AlertDetail({ id, session, search, onNavigate, go }: DatasetNavigation & { id: string; session: Session; search: string }) {
  const query = useAPI<Alert>(`/alerts/${id}`, { decode: decodeRuleJSON, retainOnRefresh: true })
  const current = query.data
  const params = new URLSearchParams(search)
  const evidenceParams = new URLSearchParams(params)
  evidenceParams.delete('back')
  const evidence = useAPI<Page<Evidence>>(`/alerts/${id}/evidence?${evidenceParams}`)
  const finding = current?.finding
  return <>
    <QueryState {...query} retry={query.reload} />
    <div className="alert-detail">
      <div>
        {current && finding && <section className="panel" aria-labelledby="alert-detail-heading">
          <div className="section-heading">
            <h2 id="alert-detail-heading">命中信息 · {alertStatus[current.status]}</h2>
            <a className="disposition-link" href="#disposition-heading">告警处置与历史</a>
          </div>
          <FindingSummary finding={finding}><AlertExplanation finding={finding} onNavigate={onNavigate} /></FindingSummary>
          <AlertDelivery id={current.id} onNavigate={onNavigate} />
        </section>}
        <section className="panel" aria-labelledby="evidence-heading"><h2 id="evidence-heading">证据时间线</h2><QueryState {...evidence} retry={evidence.reload} />
          {evidence.data && <><EvidenceTimeline items={evidence.data.items.map(item => ({ ordinal: item.ordinal, isTrigger: item.event.event_id === finding?.trigger_event_id, stage_id: item.stage_id, ...item.event, username: item.event.user?.name }))} onNavigate={onNavigate} /><Pagination offset={evidence.data.offset} pageSize={evidence.data.limit} count={evidence.data.items.length} hasMore={evidence.data.has_more} onPage={offset => { const next = new URLSearchParams(params); next.set('limit', String(evidence.data!.limit)); next.set('offset', String(offset)); go(`/alerts/${id}?${next}`) }} /></>}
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
