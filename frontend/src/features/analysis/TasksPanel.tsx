import { diagnostic } from '../../shared/api/diagnostics'
import { ListHeading } from '../../shared/ui/ListHeading'
import { EditName, ResourceTable, type RowCommand } from '../../shared/ui/ResourceTable'
import { decodeExactJSON } from '../../shared/api/client'
import { FilterForm, datasetField } from '../../shared/ui/FilterPanel'
import { column } from '../../shared/ui/column'
import { Button, Empty, Progress } from 'antd'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { useState } from 'react'
import { errorMessage, formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import type { Dataset } from '../datasets/types'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { isActive, phases, taskStatus, type Task } from './types'
import { CreateTask } from './CreateTask'

const taskOrigins = { automatic: '自动分析', manual: '手动复核', rerun: '原快照重跑' }
function taskOrigin(task: Task) { return taskOrigins[task.origin] }

function eventTime(value: number) {
  return formatTime(value).replace(/(?:\.000)? UTC$/, '')
}

export function eventRange(task: Pick<Task, 'first_event_us' | 'last_event_us'>) {
  if (task.first_event_us == null || task.last_event_us == null) return '时段未知'
  const start = eventTime(task.first_event_us)
  const end = eventTime(task.last_event_us)
  if (start === end) return start
  return start + ' 至 ' + (start.slice(0, 10) === end.slice(0, 10) ? end.slice(11) : end)
}

const pollTasks = (page: Page<Task>) => page.items.some(isActive)

export function TasksPanel({ session, search, onNavigate, go }: Navigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  const query = useAPI<Page<Task>>(`/tasks?${params}`, { pollWhen: pollTasks, decode: decodeExactJSON, refreshAfterPurge: true })
  const commands: RowCommand<Task>[] = []
  if (session.permissions.includes('tasks.rerun')) commands.push({
    label: '重跑', impact: '按原快照创建新任务。', available: task => !isActive(task),
    run: (task, key) => requestAPI('/tasks/' + task.id + '/rerun', jsonRequest('POST', {}, key), session.csrf_token),
  })
  if (session.permissions.includes('tasks.delete')) commands.push({
    label: '删除任务', group: '管理任务', danger: true, removes: true, available: task => !isActive(task),
    impact: '从任务列表移除，保留历史快照、统计与关联告警。',
    run: task => requestAPI('/tasks/' + task.id, jsonRequest('DELETE', { row_version: task.row_version }), session.csrf_token),
  })
  return <>
    <ListHeading title="分析任务" action="手动复核" icon="task">
      {session.permissions.includes('tasks.create') && (close => <CreateTask session={session} datasetID={params.get('dataset_id') ?? ''} go={go} close={close} />)}
    </ListHeading>
    <p className="page-description">任务按创建日期（UTC）排列。新日志使用这台主机启用的规则，重跑沿用原任务的规则和数据。</p>
    <section className="panel" aria-labelledby="tasks-heading">
      <div className="section-heading"><h2 id="tasks-heading" tabIndex={-1}>任务列表</h2><RefreshButton loading={query.loading} onClick={query.reload}>刷新任务</RefreshButton></div>
      <FilterForm path="/tasks" params={params} go={go} label="筛选任务" time fields={[
        { name: 'q', label: '名称或任务 ID' }, { name: 'source_host', label: '来源主机名', placeholder: '完整或部分主机名' },
        { name: 'status', label: '任务状态', options: taskStatus },
        { name: 'origin', label: '触发方式', options: taskOrigins }, datasetField,
      ]} />
      <QueryState {...query} retry={query.reload} />
      {query.data && <>{query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无符合条件的任务。请检查筛选条件、日志是否就绪，以及这台主机是否启用了规则。" /> : (
        <ResourceTable key={search} label="分析任务列表" groupBy={task => formatTime(task.created_at_us).slice(0, 10)} groupMode="date" items={query.data.items} identify={item => item.id}
            describe={task => (task.display_name || task.source_host) + ' · ' + formatTime(task.created_at_us)}
            reload={query.reload} disabled={!!query.error || query.loading}
            actions={item => <>
              <a href={'/tasks/' + item.id} onClick={event => onNavigate(event, '/tasks/' + item.id)}>查看详情</a>
              {session.permissions.includes('tasks.edit') && <EditName path="/tasks" item={item} csrf={session.csrf_token} reload={query.reload} />}
            </>}
            commands={commands}
            columns={[
              { ...column('来源主机 / 触发方式'), rowScope: 'row',
                render: (_, task) => {
                  const range = eventRange(task)
                  const host = task.source_host || '主机未知'
                  return <>{task.display_name && <><strong>{task.display_name}</strong><br /></>}<a href={`/tasks/${task.id}`} onClick={event => onNavigate(event, `/tasks/${task.id}`)}
                        aria-label={`${host}，${range} UTC，${taskOrigin(task)}，创建于${formatTime(task.created_at_us)}`}>{host}</a>
                      <br /><span className="muted">{taskOrigin(task)}</span></>
                } },
              { ...column('日志时段（UTC）'),
                render: (_, task) => eventRange(task) },
              { ...column('状态 / 阶段'),
                render: (_, task) => <><span className="state" data-tone={task.status === 'succeeded' ? 'success' : task.status === 'failed' ? 'danger' : undefined}>{taskStatus[task.status]}</span>
                    {task.status !== 'succeeded' && <><br /><span className="muted">{phases[task.phase] ?? task.phase}</span></>}
                    {task.error_code && <><br />{diagnostic(task.error_code)}</>}</> },
              { ...column('已读取 / 总事件'),
                render: (_, task) => <>{task.processed_events} / {task.total_events}</> },
              { ...column('新增 / 复用告警'),
                render: (_, task) => <>{task.new_alerts} / {task.reused_alerts}</> },
              { ...column('创建时间（UTC）'),
                render: (_, task) => <time title={formatTime(task.created_at_us)}>{formatTime(task.created_at_us).slice(11, 19)}</time> },
            ]} />
      )}<PageControls page={query.data} onPage={offset => go(pageURL('/tasks', params, offset))} /></>}
    </section>
    {!session.permissions.includes('tasks.create') && <p className="muted">审计者仅可查看任务与证据。</p>}
  </>
}

export function TaskDetail({ id, session, onNavigate, go }: Navigation & { id: string; session: Session }) {
  const query = useAPI<Task>(`/tasks/${id}`, { pollWhen: isActive, decode: decodeExactJSON, refreshAfterPurge: true })
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [key] = useState(() => crypto.randomUUID())
  async function rerun() {
    if (pending) return
    setPending(true); setError('')
    try {
      const task = await requestAPI<Task>('/tasks/' + id + '/rerun', jsonRequest('POST', {}, key), session.csrf_token)
      go('/tasks/' + task.id)
    } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }
  const task = query.data
  const snapshots = task?.snapshot.rules ?? (task?.snapshot.rule ? [task.snapshot.rule] : [])
  const sourceInput = useAPI<Dataset>('/datasets/' + (task?.dataset_id ?? ''), { enabled: !!task?.dataset_id })
  const sourceLink = sourceInput.data?.batch ? '/sources/' + sourceInput.data.batch.source_id : undefined
  return <>
    <QueryState {...query} retry={query.reload} />
    {task && <section className="panel" aria-labelledby="task-detail-heading">
      <div className="section-heading">
        <h2 id="task-detail-heading">{task.source_host || '主机未知'} · {taskOrigin(task)}</h2>
        <RefreshButton loading={query.loading} onClick={query.reload}>刷新状态</RefreshButton>
      </div>
      {task.display_name && <p>{task.display_name}</p>}
      {task.deleted && <p>已从列表删除，保留历史快照。</p>}
      <p>日志时段（UTC）　{eventRange(task)}</p>
      <p className="muted">任务创建时间　{formatTime(task.created_at_us)}</p>
      <details><summary>任务编号</summary><code>{task.id}</code></details>
      <p role="status">{taskStatus[task.status] ?? task.status}{isActive(task) && ' · ' + (phases[task.phase] ?? task.phase)} · 已读取 {task.processed_events} / {task.total_events} 条事件</p>
      {isActive(task) && task.total_events > 0 && <Progress aria-label="读取进度" percent={Math.floor(task.processed_events * 100 / task.total_events)} />}
      <p>本次使用的规则　{snapshots.map(snapshot => snapshot.spec.name + ' v' + snapshot.version).join('、')}</p>
      <QueryState {...sourceInput} retry={sourceInput.reload} />
      <p>新增告警 {task.new_alerts}，复用告警 {task.reused_alerts}。{task.stats.engine_elapsed_ns !== undefined && `引擎耗时 ${(task.stats.engine_elapsed_ns / 1e6).toFixed(2)} ms。`}</p>
      {task.error_code && <p className="error-message" role="alert">{diagnostic(task.error_code)} 本次结果未发布。</p>}
      <div className="task-actions">
        <div className="actions">
          <a href={`/alerts?task_id=${id}`} onClick={event => onNavigate(event, `/alerts?task_id=${id}`)}>查看本任务告警</a>
          <a href={`/datasets/${task.dataset_id}`} onClick={event => onNavigate(event, `/datasets/${task.dataset_id}`)}>查看输入与原文</a>
          {sourceLink && <a href={sourceLink} onClick={event => onNavigate(event, sourceLink)}>查看日志源与采集记录</a>}
        </div>
        {session.permissions.includes('tasks.rerun') && !isActive(task) && <Button type={task.status === 'failed' ? 'primary' : 'default'} disabled={pending || !!query.error || query.loading} onClick={() => void rerun()}>{pending ? '正在排队…' : '重跑原快照'}</Button>}
      </div>
      <p className="error-message" role="alert">{error}</p><JSONDetails title="固定快照、摘要与指标" value={{ error_code: task.error_code, snapshot_hash: task.snapshot_hash, snapshot: task.snapshot, stats: task.stats }} />
    </section>}
  </>
}
