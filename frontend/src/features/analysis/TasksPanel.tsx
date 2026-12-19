import { diagnostic } from '../../shared/api/diagnostics'
import { ListHeading } from '../../shared/ui/ListHeading'
import { EditName, ResourceTable, type RowCommand } from '../../shared/ui/ResourceTable'
import { decodeExactJSON } from '../../shared/api/client'
import { FilterForm, datasetField } from '../../shared/ui/FilterPanel'
import { column } from '../../shared/ui/column'
import { Empty } from 'antd'
import { formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { isActive, phases, taskStatus, type Task } from './types'
import { CreateTask } from './CreateTask'
import { eventRange, taskOrigin, taskOrigins, taskRules } from './taskPresentation'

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
                  const rules = taskRules(task)
                  const host = task.source_host || '主机未知'
                  return <>{task.display_name && <><strong>{task.display_name}</strong><br /></>}<a href={`/tasks/${task.id}`} onClick={event => onNavigate(event, `/tasks/${task.id}`)}
                        aria-label={`${host}，${range} UTC，${taskOrigin(task)}，创建于${formatTime(task.created_at_us)}`}>{host}</a>
                      <br /><span className="muted">{taskOrigin(task)}{rules.length > 0 && ' · ' + rules.length + ' 条规则'}</span></>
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
                render: (_, task) => task.status === 'succeeded' ? <>{task.new_alerts} / {task.reused_alerts}</> : '未发布' },
              { ...column('创建时间（UTC）'),
                render: (_, task) => <time title={formatTime(task.created_at_us)}>{formatTime(task.created_at_us).slice(11, 19)}</time> },
            ]} />
      )}<PageControls page={query.data} onPage={offset => go(pageURL('/tasks', params, offset))} /></>}
    </section>
    {!session.permissions.includes('tasks.create') && <p className="muted">审计者仅可查看任务与证据。</p>}
  </>
}
