import { diagnostic } from '../../shared/api/diagnostics'
import { Alert, Button, Empty, Select } from 'antd'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useConfirm } from '../../shared/ui/useConfirm'
import { decodeExactJSON } from '../../shared/api/client'
import { errorMessage, formatTime, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { Pagination, PageControls, QueryState } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import type { Dataset } from '../datasets/types'
import { FindingSummary } from './FindingSummary'
import { EvidenceTimeline } from './EvidenceTimeline'
import { taskStatus, type SandboxTask } from './types'

const active = (task: SandboxTask) => task.status === 'queued' || task.status === 'running'

export function SandboxPanel({ raw, session, onNavigate }: { raw: string; session: Session } & Pick<Navigation, 'onNavigate'>) {
  let source = ''
  try { const value = JSON.parse(raw) as { source?: string }; if (value.source === 'ssh' || value.source === 'nginx') source = value.source } catch { /* 编辑中的 JSON 由后端统一校验。 */ }
  return <Trial source={source} raw={raw} session={session} onNavigate={onNavigate} />
}

function Trial({ source, raw, session, onNavigate }: { source: string; raw: string; session: Session } & Pick<Navigation, 'onNavigate'>) {
  const confirm = useConfirm()
  const [offset, setOffset] = useState(0)
  const datasets = useAPI<Page<Dataset>>(`/datasets?limit=25&offset=${offset}&source=${source}`, { enabled: !!source })
  const [selected, setSelected] = useState<Dataset>()
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [id, setID] = useState('')
  const attempt = useRef<{ body: string; key: string } | undefined>(undefined)
  const result = useAPI<SandboxTask>('/rules/sandbox/' + id, { pollWhen: active, enabled: !!id, decode: decodeExactJSON })
  // 读取失败不代表任务结束；首次读取失败、过期或未知状态均须保留跟踪锁。
  const tracking = !!id && (!result.data || !['succeeded', 'failed'].includes(result.data.status))
  const busy = pending || tracking
  useEffect(() => { setSelected(undefined); setOffset(0) }, [source])

  async function stopTracking() {
    if (pending || !await confirm('只停止当前页面的跟踪，不会取消后台试跑。重新提交可能创建另一项任务。请保留本次结果链接，确定放弃跟踪吗？', '放弃跟踪')) return
    setID(''); setError(''); attempt.current = undefined
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!selected || busy || selected.format.split('_')[0] !== source) return
    setPending(true); setID(''); setError('')
    // 保留规则中的 int64 字面量，网络重试复用同一输入的幂等键。
    const body = '{"dataset_id":' + JSON.stringify(selected.id) + ',"spec":' + raw + '}'
    if (attempt.current?.body !== body) attempt.current = { body, key: crypto.randomUUID() }
    try {
      const task = await requestAPI<SandboxTask>('/rules/sandbox', {
        method: 'POST', headers: { 'Content-Type': 'application/json', 'Idempotency-Key': attempt.current.key }, body,
      }, session.csrf_token, decodeExactJSON)
      setID(task.id); attempt.current = undefined
    } catch (failure) {
      setError(errorMessage(failure))
    } finally { setPending(false) }
  }

  return <section className="panel" aria-labelledby="sandbox-heading">
    <h2 id="sandbox-heading">沙箱试跑</h2>
    <p>使用当前候选规则，仅分析所选数据集，不产生正式告警或通知。结果保留 24 小时。</p>
    <p className="muted">最多 10000 条事件、200 个命中、2000 条证据，运行限时 15 秒。采集批次试跑不包含其他批次上下文。</p>
    {!source ? <p>请先在规则 JSON 中填写有效的 ssh 或 nginx 来源。</p> : <>
      <QueryState {...datasets} />
      <form className="business-form" aria-busy={pending} onSubmit={submit}>
        <div className="field"><label htmlFor="sandbox-dataset">试跑数据集（必选）</label>
          <Select id="sandbox-dataset" disabled={busy} value={selected?.id} onChange={value => {
            setSelected(datasets.data?.items.find(item => item.id === value)); setError('')
          }} placeholder="请选择来源匹配的就绪数据集"
          options={[
              ...(selected && !datasets.data?.items.some(item => item.id === selected.id) ? [{ value: selected.id, label: selected.source_host + ' · ' + formatTime(selected.created_at_us) }] : []),
              ...(datasets.data?.items ?? []).map(item => ({ value: item.id,
                disabled: item.status !== 'ready' || item.valid_lines < 1 || item.valid_lines > 10000,
                label: <>{item.source_host} · {item.valid_lines} 条事件 · {formatTime(item.created_at_us)}{item.status !== 'ready' ? '（未就绪）' : item.valid_lines > 10000 ? '（超过试跑上限）' : ''}</> })),
            ]} />
        </div>
        {datasets.data && !datasets.data.items.length && <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<>暂无该来源的数据集，请先补录或等待采集。</>} />}
        <Button htmlType="submit" type="primary" disabled={busy || !selected}>{busy ? '正在试跑…' : '运行候选规则'}</Button>
        {error && <Alert showIcon type="error" title={error} />}
      </form>
      {datasets.data && <PageControls page={datasets.data} onPage={setOffset} />}
    </>}
    {id && <><p><a href={'/rules/sandbox/' + id} onClick={event => onNavigate(event, '/rules/sandbox/' + id)}>打开本次试跑结果（可刷新恢复）</a></p>
      {tracking && <p role="status">正在跟踪已受理的试跑；读取失败或修改候选规则不会新建任务。请重新加载本次结果，或明确放弃跟踪。</p>}
      {tracking && <Button disabled={pending} onClick={() => void stopTracking()}>放弃跟踪本次试跑</Button>}
      <QueryState {...result} />{result.data && <SandboxResult key={result.data.id} task={result.data} onNavigate={onNavigate} />}</>}
  </section>
}

export function SandboxDetail({ id, session, onNavigate }: { id: string; session: Session } & Pick<Navigation, 'onNavigate'>) {
  const allowed = session.permissions.includes('rules.sandbox')
  const query = useAPI<SandboxTask>('/rules/sandbox/' + id, { pollWhen: active, enabled: allowed, decode: decodeExactJSON })
  return <>
    {!allowed ? <p>当前角色不能查看沙箱结果。</p> : <section className="panel" aria-labelledby="sandbox-detail-heading">
      <h2 id="sandbox-detail-heading">规则沙箱结果</h2><QueryState {...query} />
      {query.data && <SandboxResult task={query.data} onNavigate={onNavigate} />}
    </section>}</>
}

function SandboxResult({ task, onNavigate }: { task: SandboxTask } & Pick<Navigation, 'onNavigate'>) {
  const [page, setPage] = useState(0)
  if (!task.snapshot) return <p className="error-message" role="alert">{diagnostic(task.error_code)}</p>
  const matched = task.stats.rules?.[task.snapshot.rule?.spec.rule_id ?? '']?.matched_events ?? 0
  const total = task.stats.input_events ?? 0
  return <div>
    <p role="status">{taskStatus[task.status]} · 到期时间：{formatTime(task.expires_at_us)}</p>
    <p>本次试跑使用「{task.snapshot.rule?.spec.name}」。修改编辑框后请重新试跑。</p>
    {task.status === 'failed' && <p className="error-message" role="alert">{diagnostic(task.error_code)} 未保存本次试跑结果。</p>}
    {task.status === 'succeeded' && <>
      <p>输入 {total} 条 · 符合条件 {matched} 条 · 未匹配 {total - matched} 条 · 命中 {task.findings.length} 个 · 证据引用 {task.stats.evidence_refs ?? 0} 条 · 引擎耗时 {((task.stats.engine_elapsed_ns ?? 0) / 1000000).toFixed(2)} ms</p>
      {!task.findings.length && <p>候选规则未产生命中。请结合规则、输入和匹配统计判断。</p>}
      {task.findings.slice(page * 5, page * 5 + 5).map(finding => <section className="sandbox-finding" key={finding.fingerprint}>
        <FindingSummary finding={finding} />
        <EvidenceTimeline items={finding.evidence.map((item, index) => ({ ...item, ordinal: index + 1, dataset_id: task.dataset_id }))} onNavigate={onNavigate} />
      </section>)}
      <Pagination offset={page * 5} count={task.findings.slice(page * 5, page * 5 + 5).length} pageSize={5} hasMore={(page + 1) * 5 < task.findings.length} onPage={offset => setPage(offset / 5)} />
    </>}
    <JSONDetails title="本次候选规则与输入快照" value={task.snapshot} />
  </div>
}
