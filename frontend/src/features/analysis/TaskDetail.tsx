import { useState } from 'react'
import { Button, Progress, Table } from 'antd'
import { errorMessage, formatTime, jsonRequest, requestAPI, useAPI } from '../../shared/api/business'
import { decodeExactJSON } from '../../shared/api/client'
import { diagnostic } from '../../shared/api/diagnostics'
import type { Session } from '../../shared/api/session'
import { column } from '../../shared/ui/column'
import { Icon } from '../../shared/ui/Icon'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import type { Navigation } from '../../shared/ui/navigation'
import { QueryState, RefreshButton } from '../../shared/ui/QueryState'
import type { Dataset } from '../datasets/types'
import { describeRule } from './explainFinding'
import { Severity } from './FindingSummary'
import { eventRange, taskDescription, taskOrigin, taskRules } from './taskPresentation'
import { canRerun, isActive, taskStatus, type Task } from './types'
import '../../shared/styles/task.css'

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
  const sourceInput = useAPI<Dataset>('/datasets/' + (task?.dataset_id ?? ''), { enabled: !!task?.dataset_id })
  if (!task) return <QueryState {...query} retry={query.reload} />

  const sourceID = sourceInput.data?.batch?.source_id
  const rules = taskRules(task)
  const source = rules[0]?.spec.source
  const success = task.status === 'succeeded'
  const failed = task.status === 'failed'
  const elapsed = task.stats?.engine_elapsed_ns
  const alertsPath = '/alerts?task_id=' + id
  const inputPath = '/datasets/' + task.dataset_id
  return <>
    <QueryState {...query} retry={query.reload} />
    <section className="panel task-report" aria-labelledby="task-detail-heading">
      <div className="task-result" data-status={task.status}>
        <div className="task-conclusion" role="status">
          <h2 id="task-detail-heading">
            <Icon name={success ? 'check' : failed ? 'error' : 'clock'} size={30} />
            {success ? '分析成功' : failed ? '分析失败' : taskStatus[task.status] ?? task.status}
          </h2>
          <div>{taskDescription(task)}{(failed || !task.snapshot) && <p>{diagnostic(task.error_code)}</p>}</div>
        </div>
        <div className="actions">
          <RefreshButton loading={query.loading} onClick={query.reload}>刷新状态</RefreshButton>
          {session.permissions.includes('tasks.rerun') && canRerun(task) &&
            <Button icon={<Icon name="task" />} type={failed ? 'primary' : 'default'} disabled={pending || !!query.error || query.loading}
              onClick={() => void rerun()}>{pending ? '正在排队…' : '重跑原快照'}</Button>}
        </div>
      </div>
      {error && <p className="error-message" role="alert">{error}</p>}
      {isActive(task) && task.total_events > 0 && <Progress aria-label="读取进度" status="normal" showInfo={false}
        percent={Math.floor(task.processed_events * 100 / task.total_events)} />}
      {task.deleted && <p className="stage-note">已从列表删除，保留历史快照。</p>}
      <div className="task-context">
        <div className="task-host" role="group" aria-label="来源主机">
          <Icon name="server" size={28} />
          <div><strong>{task.source_host || '主机未知'}</strong>
            <span className="muted">{source && (source === 'nginx' ? 'Nginx' : source.toUpperCase()) + ' · '}{taskOrigin(task)}{task.display_name && ' · ' + task.display_name}</span>
          </div>
        </div>
        <div><span><Icon name="calendar" size={16} />本批日志时段（UTC）</span>{eventRange(task)}</div>
        <div><span><Icon name="clock" size={16} />任务创建时间</span>{formatTime(task.created_at_us)}</div>
      </div>
      <dl className="task-numbers">
        <div><dt>已读取事件</dt><dd>{task.processed_events} <span>/ {task.total_events}</span></dd></div>
        <div><dt>新增告警</dt><dd>{success ? task.new_alerts : '—'}</dd></div>
        <div><dt>复用告警</dt><dd>{success ? task.reused_alerts : '—'}</dd></div>
        <div><dt>引擎耗时</dt><dd>{elapsed == null ? '—' : <>{(elapsed / 1e6).toFixed(2)} <span>ms</span></>}</dd></div>
      </dl>
      {task.snapshot?.source_scope && <small>已读取事件按回放范围统计，仅发布由本批次触发的告警。</small>}
      <div className="actions task-links">
        {success && <Button type="primary" icon={<Icon name="bell" />} href={alertsPath}
          onClick={event => onNavigate(event, alertsPath)}>查看本任务告警</Button>}
        <Button icon={<Icon name="database" />} href={inputPath} onClick={event => onNavigate(event, inputPath)}>查看输入与原文</Button>
        {sourceID && <Button icon={<Icon name="layers" />} href={'/sources/' + sourceID}
          onClick={event => onNavigate(event, '/sources/' + sourceID)}>查看日志源与采集记录</Button>}
      </div>
      <QueryState {...sourceInput} retry={sourceInput.reload} />
    </section>
    <section className="panel task-rules" aria-labelledby="task-rules-heading">
      <h2 id="task-rules-heading">本次规则（{rules.length}）</h2>
      {rules.length === 0 ? <p>快照中没有可显示的规则。</p> :
        <div className="table-scroll" role="region" tabIndex={0} aria-labelledby="task-rules-heading">
          <Table className="data-table responsive-table" pagination={false} rowKey={rule => rule.spec.rule_id} dataSource={rules}
            columns={[
              { ...column('规则编号'), render: (_, rule) => rule.spec.rule_id },
              { ...column('版本'), render: (_, rule) => <span className="rule-version">v{rule.version}</span> },
              { ...column('规则名称'), rowScope: 'row', render: (_, { spec, version }) => {
                const path = '/rules/' + spec.rule_id + '/versions/' + version
                return <a href={path} onClick={event => onNavigate(event, path)}>{spec.name}</a>
              } },
              { ...column('规则描述'), render: (_, { spec }) => spec.description?.trim() || describeRule(spec) },
              { ...column('严重性'), render: (_, rule) => <Severity level={rule.spec.severity} /> },
              { ...column('时间窗口'), render: (_, { spec }) => spec.window_seconds % 60 ? spec.window_seconds + ' 秒' : spec.window_seconds / 60 + ' 分钟' },
            ]} />
        </div>}
    </section>
    <div className="panel task-technical">
      <details><summary>任务编号</summary><code>{task.id}</code></details>
      <JSONDetails title="固定快照、摘要与指标" value={{ error_code: task.error_code, snapshot_hash: task.snapshot_hash, snapshot: task.snapshot, stats: task.stats }} />
    </div>
  </>
}
