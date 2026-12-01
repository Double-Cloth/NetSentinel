import { useAPI, filterParams, datetimeValue, formatTime, type Page } from '../../shared/api/business'
import { Pagination, QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { alertStatus, severityNames, type Alert, type Evidence } from './types'

export function AlertsPanel({ search, onNavigate, go }: DatasetNavigation & { search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  const query = useAPI<Page<Alert>>(`/alerts?${params}`)
  return <>
    <p className="page-description">查看引擎实际命中的线索及完整证据。没有告警不代表没有风险；人工认领、处置和通知仍在开发中。</p>
    <search><form key={search} className="filter-form" method="get" action="/alerts" aria-label="筛选告警" onSubmit={event => { event.preventDefault(); go(`/alerts?${filterParams(event.currentTarget)}`) }}>
      <div className="field"><label htmlFor="alert-rule">规则 ID</label><input id="alert-rule" name="rule_id" defaultValue={params.get('rule_id') ?? ''} /></div>
      <div className="field"><label htmlFor="alert-severity">严重性</label><select id="alert-severity" name="severity" defaultValue={params.get('severity') ?? ''}><option value="">全部严重性</option>{Object.entries(severityNames).map(([value, label]) => <option value={value} key={value}>{label}</option>)}</select></div>
      <div className="field"><label htmlFor="alert-status">告警状态</label><select id="alert-status" name="status" defaultValue={params.get('status') ?? ''}><option value="">全部状态</option>{Object.entries(alertStatus).map(([value, label]) => <option value={value} key={value}>{label}</option>)}</select></div>
      <div className="field"><label htmlFor="alert-ip">证据来源 IP</label><input id="alert-ip" name="src_ip" defaultValue={params.get('src_ip') ?? ''} /></div>
      <div className="field"><label htmlFor="alert-task">任务 ID</label><input id="alert-task" name="task_id" defaultValue={params.get('task_id') ?? ''} /></div>
      <div className="field field-time"><label htmlFor="alert-from">起始时间（UTC）</label><input id="alert-from" name="from_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('from_us'))} /></div>
      <div className="field field-time"><label htmlFor="alert-to">结束时间（UTC）</label><input id="alert-to" name="to_us" type="datetime-local" step="1" defaultValue={datetimeValue(params.get('to_us'))} /></div>
      <button type="submit">筛选告警</button><button type="button" onClick={() => go('/alerts')}>清除筛选</button>
    </form></search>
    <section className="panel" aria-labelledby="alerts-heading"><div className="section-heading"><h2 id="alerts-heading">站内告警</h2><button type="button" disabled={query.loading} onClick={query.reload}>刷新告警</button></div><QueryState {...query} retry={query.reload} />
      {query.data && <>{query.data.items.length === 0 ? <p>没有符合条件的告警。请同时核对输入、任务状态及解析诊断。</p> : <AlertTable alerts={query.data.items} onNavigate={onNavigate} />}<Pagination offset={query.data.offset} pageSize={query.data.limit} count={query.data.items.length} hasMore={query.data.has_more} onPage={offset => { params.set('offset', String(offset)); go(`/alerts?${params}`) }} /></>}
    </section>
  </>
}

function AlertTable({ alerts, onNavigate }: { alerts: Alert[]; onNavigate: DatasetNavigation['onNavigate'] }) {
  return <div className="table-scroll" role="region" aria-label="告警列表" tabIndex={0}><table className="data-table"><thead><tr><th scope="col">规则 / 严重性</th><th scope="col">状态</th><th scope="col">分组</th><th scope="col">触发时间</th><th scope="col">证据</th></tr></thead><tbody>{alerts.map(alert => <tr key={alert.id}><th scope="row">{alert.finding.rule_id} v{alert.finding.rule_version}<br />{severityNames[alert.finding.severity]}</th><td>{alertStatus[alert.status]}</td><td>{alert.finding.group_values.map(String).join(' / ')}</td><td>{formatTime(alert.finding.trigger_time_us)}</td><td><a href={`/alerts/${alert.id}`} onClick={event => onNavigate(event, `/alerts/${alert.id}`)}>查看告警证据</a></td></tr>)}</tbody></table></div>
}

export function AlertDetail({ id, search, onNavigate, go }: DatasetNavigation & { id: string; search: string }) {
  const query = useAPI<Alert>(`/alerts/${id}`)
  const params = new URLSearchParams(search)
  const evidence = useAPI<Page<Evidence>>(`/alerts/${id}/evidence?${params}`)
  const finding = query.data?.finding
  return <>
    <p><a href="/alerts" onClick={event => onNavigate(event, '/alerts')}>返回告警列表</a></p><QueryState {...query} retry={query.reload} />
    {query.data && finding && <section className="panel" aria-labelledby="alert-detail-heading"><h2 id="alert-detail-heading">{finding.rule_id} v{finding.rule_version} · 严重性：{severityNames[finding.severity]}</h2><p>{alertStatus[query.data.status]} · 实际计数 {finding.actual_count} / 阈值 {finding.threshold}</p><p>{finding.group_fields.map((field, index) => `${field} = ${String(finding.group_values[index])}`).join('；')}</p><p>闭合窗口 [{formatTime(finding.window_start_us)}, {formatTime(finding.window_end_us)}]，完整证据共 {finding.evidence.length} 条。</p><p>人工认领、处置与通知仍在开发中。</p><details><summary>规则、结果与稳定身份</summary><pre>{JSON.stringify({ reason_code: finding.reason_code, spec_hash: finding.spec_hash, engine_semantics_version: finding.engine_semantics_version, fingerprint: finding.fingerprint, result_digest: finding.result_digest }, null, 2)}</pre></details></section>}
    <section className="panel" aria-labelledby="evidence-heading"><h2 id="evidence-heading">证据时间线</h2><QueryState {...evidence} retry={evidence.reload} />
      {evidence.data && <><div className="table-scroll" role="region" aria-label="完整告警证据" tabIndex={0}><table className="data-table"><thead><tr><th scope="col">证据 / 输入序号</th><th scope="col">UTC 时间</th><th scope="col">类型 / 来源</th><th scope="col">原始位置</th></tr></thead><tbody>{evidence.data.items.map(item => <tr key={item.ordinal}><th scope="row">{item.ordinal} / #{item.event.event_index}</th><td>{formatTime(item.event.event_time_us)}</td><td>{item.event.kind}<br />{item.event.src_ip} · {item.event.user?.name ?? ''}</td><td><a href={`/datasets/${item.event.dataset_id}?view=lines&line=${item.event.raw_ref.line_no}`} onClick={event => onNavigate(event, `/datasets/${item.event.dataset_id}?view=lines&line=${item.event.raw_ref.line_no}`)}>查看原始第 {item.event.raw_ref.line_no} 行</a></td></tr>)}</tbody></table></div><Pagination offset={evidence.data.offset} pageSize={evidence.data.limit} count={evidence.data.items.length} hasMore={evidence.data.has_more} onPage={offset => go(`/alerts/${id}?limit=${evidence.data!.limit}&offset=${offset}`)} /></>}
    </section>
  </>
}

export function RecentAlerts({ onNavigate }: Pick<DatasetNavigation, 'onNavigate'>) {
  const query = useAPI<Page<Alert>>('/alerts?status=open&limit=5')
  return <section className="panel" aria-labelledby="recent-alerts-heading"><div className="section-heading"><h2 id="recent-alerts-heading">最近待处置告警</h2><a href="/alerts" onClick={event => onNavigate(event, '/alerts')}>查看全部告警</a></div><QueryState {...query} retry={query.reload} />{query.data && (query.data.items.length ? <AlertTable alerts={query.data.items} onNavigate={onNavigate} /> : <p>暂无待处置告警，请同时检查输入和分析任务；无告警不代表无风险。</p>)}</section>
}
