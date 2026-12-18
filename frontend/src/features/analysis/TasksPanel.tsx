import { column } from '../../shared/ui/column'
import { Alert, AutoComplete, Button, Empty, Input, Progress, Table } from 'antd'
import { FilterSelect } from '../../shared/ui/FilterSelect'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { useRef, useState, type FormEvent } from 'react'
import { errorMessage, filterParams, formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { Pagination, QueryState } from '../../shared/ui/QueryState'
import type { Dataset } from '../datasets/types'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { isActive, phases, taskStatus, type Task } from './types'
import { decodeRuleJSON } from './ruleSpec'

function taskOrigin(task: Task) {
  return task.origin === 'automatic' ? '自动分析' : task.origin === 'rerun' ? '原快照重跑' : '手动复核'
}

function eventTime(value: number) {
  // 与精确 JSON 解码器兼容，保留毫秒以下的有效位。
  const us = BigInt(JSON.stringify(value))
  const remainder = Number((us % 1000n + 1000n) % 1000n)
  const time = formatTime(value).replace(' UTC', '')
  return remainder ? time + String(remainder).padStart(3, '0') : time.replace(/\.000$/, '')
}

export function eventRange(task: Pick<Task, 'first_event_us' | 'last_event_us'>) {
  if (task.first_event_us == null || task.last_event_us == null) return '时段未知'
  const start = eventTime(task.first_event_us)
  const end = eventTime(task.last_event_us)
  if (start === end) return start
  return start + ' 至 ' + (start.slice(0, 10) === end.slice(0, 10) ? end.slice(11) : end)
}

const pollTasks = (page: Page<Task>) => page.items.some(isActive)

export function TasksPanel({ session, search, onNavigate, go }: DatasetNavigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  const query = useAPI<Page<Task>>(`/tasks?${params}`, { pollWhen: pollTasks, decode: decodeRuleJSON })
  return <>
    <p className="page-description">采集或补录的批次就绪后，系统按日志来源匹配已启用的规则并创建任务。管理员和分析员也可手动复核。</p>
    <search><form key={search} className="filter-form" method="get" action="/tasks" aria-label="筛选任务" onSubmit={event => {
      event.preventDefault(); const next = filterParams(event.currentTarget); go(`/tasks?${next}`)
    }}>
      <div className="field">
        <label htmlFor="task-host">来源主机名</label>
        <Input type="search" id="task-host" name="source_host" placeholder="输入完整或部分主机名" defaultValue={params.get('source_host') ?? ''} />
      </div>
      <div className="field">
        <label htmlFor="task-status">任务状态</label>
        <FilterSelect id="task-status" name="status" defaultValue={params.get('status') ?? ''}
          options={[{ value: '', label: '全部状态' }, ...Object.entries(taskStatus).map(([value, label]) => ({ value, label }))]} />
      </div>
      <div className="field">
        <label htmlFor="task-dataset">数据集 ID</label>
        <Input id="task-dataset" name="dataset_id" defaultValue={params.get('dataset_id') ?? ''} />
      </div>
      <Button htmlType="submit" type="primary">筛选任务</Button>
      <Button htmlType="reset" onClick={() => go('/tasks')}>清除筛选</Button>
    </form></search>
    <section className="panel" aria-labelledby="tasks-heading"><div className="section-heading"><h2 id="tasks-heading">任务列表</h2><Button loading={query.loading} onClick={query.reload}>刷新任务</Button></div>
      <QueryState loading={query.loading && !query.data} error={query.error} retry={query.reload} />
      {query.data && <>{query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无符合条件的任务。请核对筛选条件或输入状态。" /> : (
        <div className="table-scroll" role="region" aria-label="分析任务列表" tabIndex={0}>
          <Table className="data-table responsive-table" pagination={false} rowKey="id" dataSource={query.data.items}
            columns={[
              { ...column('来源主机 / 触发方式'), rowScope: 'row',
                render: (_, task) => {
                  const range = eventRange(task)
                  const host = task.source_host || '主机未知'
                  return <><a href={`/tasks/${task.id}`} onClick={event => onNavigate(event, `/tasks/${task.id}`)}
                        aria-label={`${host}，${range} UTC，${taskOrigin(task)}，创建于${formatTime(task.created_at_us)}`}>{host}</a>
                      <br /><span className="muted">{taskOrigin(task)}</span></>
                } },
              { ...column('日志时段（UTC）'),
                render: (_, task) => eventRange(task) },
              { ...column('状态 / 阶段'),
                render: (_, task) => <><span className="state" data-tone={task.status === 'succeeded' ? 'success' : task.status === 'failed' ? 'danger' : undefined}>{taskStatus[task.status]}</span>
                    <br /><span className="muted">{phases[task.phase] ?? task.phase}</span>
                    {task.error_code && <><br /><code>{task.error_code}</code></>}</> },
              { ...column('已读取 / 总事件'),
                render: (_, task) => <>{task.processed_events} / {task.total_events}</> },
              { ...column('新增 / 复用告警'),
                render: (_, task) => <>{task.new_alerts} / {task.reused_alerts}</> },
              { ...column('任务创建时间'),
                render: (_, task) => formatTime(task.created_at_us) },
            ]} />
        </div>
      )}<Pagination offset={query.data.offset} count={query.data.items.length} hasMore={query.data.has_more} pageSize={query.data.limit} onPage={offset => { params.set('offset', String(offset)); go(`/tasks?${params}`) }} /></>}
    </section>
    {session.permissions.includes('tasks.create') ? <CreateTask key={params.get('dataset_id') ?? ''} session={session} datasetID={params.get('dataset_id') ?? ''} go={go} /> : <p className="muted">审计者仅可查看任务与证据。</p>}
  </>
}

function CreateTask({ session, datasetID, go }: { session: Session; datasetID: string; go: DatasetNavigation['go'] }) {
  const datasets = useAPI<Page<Dataset>>('/datasets?limit=100')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const key = useRef<{ value: string; key: string } | null>(null)
  const [value, setValue] = useState(datasetID)
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault(); if (pending) return
    if (!value) return
    if (key.current?.value !== value) key.current = { value, key: crypto.randomUUID() }
    setPending(true); setError('')
    try {
      const options = jsonRequest('POST', { dataset_id: value })
      options.headers = { ...options.headers, 'Idempotency-Key': key.current!.key }
      const task = await requestAPI<Task>('/tasks', options, session.csrf_token)
      key.current = null; go(`/tasks/${task.id}`)
    } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }
  return <section className="panel" aria-labelledby="create-task-heading"><h2 id="create-task-heading" tabIndex={-1}>手动复核</h2><p>选择就绪数据集，使用当前启用且来源匹配的最新发布版本分析该批次。</p>
    <form className="business-form" method="post" aria-labelledby="create-task-heading" onSubmit={submit}>
      <div className="field">
        <label htmlFor="analysis-dataset">待分析数据集 ID（必填）</label>
        <AutoComplete id="analysis-dataset" value={value} onChange={setValue} disabled={pending}
          placeholder="输入数据集 ID，或选择就绪数据集"
          showSearch={{ filterOption: (text, option) => String(option?.label).toLowerCase().includes(text.toLowerCase()) }}
          options={datasets.data?.items.filter(dataset => dataset.status === 'ready').map(dataset => ({
            value: dataset.id, label: dataset.source_host + ' · ' + formatTime(dataset.created_at_us) + ' · ' + dataset.id,
          }))} />
      </div>
      <QueryState {...datasets} retry={datasets.reload} />
      <Button htmlType="submit" type="primary" loading={pending} disabled={!value}>{pending ? '正在排队…' : '创建复核任务'}</Button>
      {error && <Alert type="error" showIcon title={error} />}
    </form>

  </section>
}

export function TaskDetail({ id, session, onNavigate, go }: DatasetNavigation & { id: string; session: Session }) {
  const query = useAPI<Task>(`/tasks/${id}`, { pollWhen: isActive, decode: decodeRuleJSON })
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [key] = useState(() => crypto.randomUUID())
  async function rerun() {
    if (pending) return; setPending(true); setError('')
    try { const options = jsonRequest('POST', {}); options.headers = { ...options.headers, 'Idempotency-Key': key }; const task = await requestAPI<Task>(`/tasks/${id}/rerun`, options, session.csrf_token); go(`/tasks/${task.id}`) }
    catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }
  const task = query.data
  const snapshots = task?.snapshot.rules ?? (task?.snapshot.rule ? [task.snapshot.rule] : [])
  const sourceInput = useAPI<Dataset>('/datasets/' + (task?.dataset_id ?? ''), { enabled: !!task?.dataset_id })
  const sourceLink = sourceInput.data?.batch ? '/settings/sources/' + sourceInput.data.batch.source_id : undefined
  return <>
    <QueryState loading={query.loading && !task} error={query.error} retry={query.reload} />
    {task && <section className="panel" aria-labelledby="task-detail-heading">
      <div className="section-heading">
        <h2 id="task-detail-heading">{task.source_host || '主机未知'} · {taskOrigin(task)}</h2>
        <Button loading={query.loading} onClick={query.reload}>刷新状态</Button>
      </div>
      <p>日志时段（UTC）　{eventRange(task)}</p>
      <p className="muted">任务创建时间　{formatTime(task.created_at_us)}</p>
      <p className="muted">任务 ID　<code>{task.id}</code></p>
      <p role="status">{taskStatus[task.status]} · {phases[task.phase] ?? task.phase} · 已读取 {task.processed_events} / {task.total_events} 条事件</p>
      {isActive(task) && task.total_events > 0 && <Progress aria-label="读取进度" percent={Math.floor(task.processed_events * 100 / task.total_events)} />}
      <p>规则快照：{snapshots.map(snapshot => snapshot.spec.rule_id + ' v' + snapshot.version).join('、')}</p>
      <QueryState {...sourceInput} retry={sourceInput.reload} />
      {sourceLink && <p><a href={sourceLink} onClick={event => onNavigate(event, sourceLink)}>查看日志源与采集记录</a></p>}
      <p>新增告警 {task.new_alerts}，复用告警 {task.reused_alerts}。{task.stats.engine_elapsed_ns !== undefined && `引擎耗时 ${(task.stats.engine_elapsed_ns / 1e6).toFixed(2)} ms。`}</p>
      {task.error_code && <p className="error-message" role="alert">执行失败：{task.error_code}。阶段：{phases[task.phase] ?? task.phase}。没有发布本次暂存结果，可在排除原因后重跑原快照。</p>}
      <div className="actions"><a href={`/datasets/${task.dataset_id}`} onClick={event => onNavigate(event, `/datasets/${task.dataset_id}`)}>查看输入与原文</a><a href={`/alerts?task_id=${id}`} onClick={event => onNavigate(event, `/alerts?task_id=${id}`)}>查看本任务告警</a>{session.permissions.includes('tasks.create') && <Button disabled={pending || isActive(task) || !!query.error || query.loading} onClick={() => void rerun()}>{pending ? '正在排队…' : '重跑原快照'}</Button>}</div>
      <p className="error-message" role="alert">{error}</p><JSONDetails title="固定快照、摘要与指标" value={{ snapshot_hash: task.snapshot_hash, snapshot: task.snapshot, stats: task.stats }} />
    </section>}
  </>
}
