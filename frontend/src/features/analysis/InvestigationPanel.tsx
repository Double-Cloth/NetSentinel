import { Alert, Button, Select, Tag } from 'antd'
import { useRef, useState } from 'react'
import { errorMessage, formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import { ApiError, decodeExactJSON } from '../../shared/api/client'
import type { Session } from '../../shared/api/session'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import { EvidenceTimeline } from './EvidenceTimeline'
import type { Alert as AlertRecord } from './types'
import './investigation.css'

const states = { queued: '排队中', running: '调查中', succeeded: '已核验', inconclusive: '待核查', failed: '调查失败', cancelled: '已取消' }
const goals = { related: '核查关联行为', explain: '解释本次命中' }
type Goal = keyof typeof goals
interface Entry {
  id: string; actor_id: string; goal: Goal; created_at_us: number; status: keyof typeof states; reason: string
}
interface Fact {
  ref: string; text: string; time_us?: number; alert_id?: string; kind?: string; dataset_id?: string; line_no?: number; origins?: string[]
  stages?: Record<string, string>
  scope?: { from_us: number; to_us: number; first_event_us: number; last_event_us: number; offset: number; has_more: boolean }
}
interface Run extends Entry {
  steps?: { purpose: string; tool: string; count: number; elapsed_ms: number; summary: string }[]
  facts?: Record<string, Fact>
  report?: { partial?: boolean; decision: string; summary: string; impact?: string; refs: string[]; timeline: string[]; hypothesis: string; alternative: string; missing: string; check: string; draft: string }
}
type Props = Pick<Navigation, 'onNavigate'> & { session: Session; alert: AlertRecord; fill: (draft: string) => boolean }

function active(run: Entry) {
  return run.status === 'queued' || run.status === 'running'
}

function statusLabel(run: Run) {
  if (run.report?.partial) return '部分结果'
  if (run.status === 'inconclusive' && (run.reason === '待补充日志' || run.report?.decision === 'no_success_in_scope')) return '待补充日志'
  return states[run.status]
}

export function InvestigationPanel({ alert, session, fill, onNavigate }: Props) {
  const [goal, setGoal] = useState<Goal>('related')
  const [offset, setOffset] = useState(0)
  const [selected, setSelected] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const attempt = useRef<{ intent: string; key: string } | null>(null)
  const base = '/alerts/' + alert.id + '/investigations'
  const history = useAPI<Page<Entry> & { unavailable: string }>(base + '?limit=5&offset=' + offset,
    { refreshAfterPurge: true, pollWhen: page => page.items.some(active) })
  const page = history.data
  const id = selected || page?.items[0]?.id
  const detail = useAPI<Run>('/investigations/' + id, { enabled: !!id, decode: decodeExactJSON, pollWhen: active, refreshAfterPurge: true })
  const run = detail.data
  const admin = session.permissions.includes('alerts.assign')
  const allowed = session.permissions.includes('alerts.act')
  const canStart = allowed && page && !page.unavailable && !history.error
  const busy = pending || page?.items.some(item => item.actor_id === session.user.id && active(item))

  async function command(target: Goal, cancel?: string) {
    if (pending) return
    setPending(true)
    setError('')
    const intent = cancel || target
    if (attempt.current?.intent !== intent) attempt.current = { intent, key: crypto.randomUUID() }
    try {
      const result = await requestAPI<Entry>(cancel ? '/investigations/' + cancel + '/cancel' : base,
        jsonRequest('POST', cancel ? {} : { goal: target }, attempt.current.key), session.csrf_token)
      attempt.current = null
      if (!cancel) setOffset(0)
      setSelected(result.id)
      history.reload()
      if (id === result.id) detail.reload()
    } catch (failure) {
      if (failure instanceof ApiError && failure.status >= 400 && failure.status < 500) attempt.current = null
      setError(errorMessage(failure))
      history.reload()
    } finally { setPending(false) }
  }

  return <section className="panel investigation" aria-labelledby="investigation-heading">
    <div className="section-heading"><h2 id="investigation-heading">Agent 调查</h2>
      <RefreshButton loading={history.loading || detail.loading} onClick={() => { history.reload(); detail.reload() }}>刷新调查</RefreshButton>
    </div>
    <QueryState {...history} />
    {page?.unavailable && <p className="muted">{page.unavailable}</p>}
    {!allowed && <p className="muted">当前账号仅可查看调查记录。</p>}
    {canStart && <>
      <p className="muted">只读核查已入库的记录。主机、IP 和账户用别名发送给已配置的模型。</p>
      <div className="actions">
        <label htmlFor="investigation-goal">调查目标</label>
        <Select id="investigation-goal" value={goal} disabled={pending} onChange={setGoal}
          options={Object.entries(goals).map(([value, label]) => ({ value, label }))} />
        <Button type="primary" disabled={busy} onClick={() => void command(goal)}>开始调查</Button>
      </div>
    </>}
    {error && <p role="alert" className="error-message">{error}</p>}
    {page && !page.items.length && !offset && !page.unavailable && <p className="muted">暂无调查记录。</p>}
    {page && (!!page.items.length || offset > 0) && <>
      <div className="field">
        <label htmlFor="investigation-history">调查历史（本地时间）</label>
        <Select id="investigation-history" value={page.items.some(item => item.id === id) ? id : undefined} placeholder="选择本页记录"
          disabled={pending} onChange={value => { setSelected(value); setError('') }}
          optionRender={({ data }) => <div>{data.label}<br /><span className="muted">{data.state}</span></div>}
          options={page.items.map(item => ({
            value: item.id,
            label: [goals[item.goal], formatTime(item.created_at_us).slice(0, 19)].join(' · '),
            state: statusLabel(run?.id === item.id ? run : item),
            title: formatTime(item.created_at_us),
          }))} />
      </div>
      {(page.has_more || offset > 0) && <PageControls page={page} onPage={next => { setOffset(next); setSelected('') }} />}
    </>}
    <QueryState {...detail} />
    {run && <div className="investigation-result">
      <div className="actions" role="status">
        <Tag color={run.status === 'failed' ? 'error' : run.status === 'inconclusive' ? 'warning' : run.status === 'succeeded' ? 'success' : 'default'}>{statusLabel(run)}</Tag>
        {run.report ? <h3>事件经过</h3> : <strong>{goals[run.goal]}</strong>}
        {active(run) && <span>已完成 {run.steps?.length ?? 0} 步</span>}
        {run.status === 'cancelled' && run.reason}
        {active(run) && allowed && (admin || run.actor_id === session.user.id) &&
          <Button disabled={pending || !!detail.error} onClick={() => void command(run.goal, run.id)}>取消调查</Button>}
        {canStart && !active(run) && run.status !== 'succeeded' &&
          <Button disabled={busy} onClick={() => void command(run.goal)}>重试调查</Button>}
      </div>
      {run.status === 'failed' && <Alert type="error" showIcon title={run.reason === '调查预算耗尽'
        ? '本次调查达到调用或内容上限，未能生成报告。可查看已有步骤或重新调查。'
        : run.reason} />}
      {run.report && run.facts && <VerifiedReport key={run.id} run={run} alert={alert} onNavigate={onNavigate}
        fill={fill} canFill={allowed && !detail.error && (admin || alert.assignee_id === session.user.id)} />}
      {!!run.steps?.length && <details key={run.id + run.status} open={active(run) || run.status === 'failed'}>
        <summary>核查步骤（{run.steps.length}）</summary>
        <ol className="action-history">{run.steps.map((step, index) => <li key={index}>
          <strong>{step.purpose}</strong> · <code>{step.tool}</code>
          <p className="muted">{step.summary} · {step.count} 条 · {step.elapsed_ms} ms</p>
        </li>)}</ol>
      </details>}
    </div>}
  </section>
}

function VerifiedReport({ run, alert, fill, onNavigate, canFill }: Omit<Props, 'session'> & { run: Run; canFill: boolean }) {
  const [blocked, setBlocked] = useState(false)
  const report = run.report!
  const facts = run.facts!
  const label = (ref: string) => ref.split('_')[0]
  const events = report.timeline.map(ref => facts[ref])
  const items = events.map((event, index) => {
    const origins = event.origins ?? []
    const source = origins.some(ref => ref.startsWith('A1_')) ? '命中证据' : origins.some(ref => ref.startsWith('A')) ? '关联证据' : '补充事件'
    const stages = Object.values(event.stages ?? {})
    return { ordinal: index + 1, event_time_us: event.time_us!, dataset_id: event.dataset_id!, raw_ref: { line_no: event.line_no! },
      stage_id: stages.length === 1 ? stages[0] : undefined,
      kind: event.kind, reference: label(event.ref) + ' · ' + source + '（' + origins.map(label).join('、') + '）' }
  })
  // 兼容早期调查记录，不改写已保存的结论和备注。
  const impact = report.impact || (!report.partial && report.hypothesis &&
    [report.hypothesis, report.alternative].filter(Boolean).join('。') + '。')
  return <>
    <div className="investigation-story">
      <p>{report.summary}</p>
      {report.missing && <p className={run.status === 'inconclusive' ? 'investigation-limit' : 'muted'}>
        {report.partial && !report.missing.includes(run.reason) && run.reason + '。'}{report.missing}
      </p>}
      {impact && <><h3>可能原因与影响</h3><p>{impact}</p></>}
      <h3>{report.partial || report.decision === 'inconclusive' ? '下一步核查' : '建议处置'}</h3>
      <p>{report.check}</p>
    </div>
    {canFill && <div className="actions">
      <Button onClick={() => setBlocked(!fill(report.draft))}>填入备注</Button>
      <span className="muted">填入后可编辑，确认后由你提交。</span>
    </div>}
    {blocked && <p role="alert">请核对处置权限和版本，并确保已选择追加备注且输入框为空。原输入已保留。</p>}
    <details className="investigation-draft">
      <summary>预览备注草稿</summary>
      <p>{report.draft}</p>
    </details>
    <details>
      <summary>核验依据与时间线（{items.length} 条事件）</summary>
      <div className="investigation-evidence">
        {!!report.refs.length && <span className="muted">{report.partial ? '已查引用' : '结论引用'} {report.refs.map(label).join('、')} · 时间线按事件去重</span>}
        {Object.values(facts).filter(f => !f.kind).map(f => {
          const target = f.alert_id && f.alert_id !== alert.id ? '/alerts/' + encodeURIComponent(f.alert_id) : ''
          const scope = f.scope
          return <div key={f.ref}><strong>{label(f.ref)}</strong> · {f.text}
            {target && <> · <a href={target} onClick={event => onNavigate(event, target)}>查看关联告警</a></>}
            {scope && <p className="muted">查询区间 {formatTime(scope.from_us)} 至 {formatTime(scope.to_us)}<br />
              在库首末事件 {formatTime(scope.first_event_us)} 至 {formatTime(scope.last_event_us)}<br />
              偏移 {scope.offset} · {scope.has_more ? '结果已截断，仍有下一页' : '已到末页'} · 首末时间不保证日志连续</p>}
          </div>
        })}
        {!!items.length && <EvidenceTimeline items={items} onNavigate={onNavigate} />}
      </div>
    </details>
  </>
}
