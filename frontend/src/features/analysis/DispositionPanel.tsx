import { Alert, Button, Input, Select } from 'antd'
import { useConfirm } from '../../shared/ui/useConfirm'
import { DispositionConfirmation } from './DispositionConfirmation'
import { useEffect, useImperativeHandle, useRef, useState, type FormEvent, type Ref } from 'react'
import { ApiError } from '../../shared/api/client'
import { errorMessage, formatTime, requestAPI, useAPI, type Page } from '../../shared/api/business'
import { roleNames, type Session } from '../../shared/api/session'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { Icon } from '../../shared/ui/Icon'
import { alertStatus, type Alert as AlertRecord, type AlertAction, type Assignee } from './types'
import './disposition.css'

const actionNames: Record<string, string> = { claim: '认领', assign: '转派', comment: '追加备注', close: '关闭告警', false_positive: '标记误报' }

export interface CommentForm { fill: (draft: string) => boolean }

export function DispositionPanel({ ref, alert, session, loading, readError, readRevision, onRefresh }: {
  ref?: Ref<CommentForm>
  alert: AlertRecord; session: Session; loading: boolean; readError: boolean; readRevision?: number; onRefresh: () => void
}) {
  const confirm = useConfirm()
  const [action, setAction] = useState('comment')
  const [reason, setReason] = useState('')
  const [target, setTarget] = useState<Assignee>()
  const [pending, setPending] = useState(false)
  const [recovery, setRecovery] = useState<'permission' | 'conflict'>()
  const [refreshRequest, setRefreshRequest] = useState<{ before?: number; resetAttempt: boolean }>()
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const locked = useRef(false)
  const errorRef = useRef<HTMLParagraphElement>(null)
  const attempt = useRef<{ signature: string; body: string; key: string } | undefined>(undefined)
  const admin = session.permissions.includes('alerts.assign')
  const canAct = session.permissions.includes('alerts.act') && (admin || alert.assignee_id === session.user.id)
  const claimable = session.permissions.includes('alerts.claim') && alert.status === 'open' && !alert.assignee_id
  const active = alert.status === 'acknowledged'
  const [editingVersion, setEditingVersion] = useState<number>()
  const changed = editingVersion !== undefined && editingVersion !== alert.row_version && (!!reason || !!target)
  const disabled = pending || loading || readError || !!recovery || !!refreshRequest || changed
  const terminal = action === 'close' || action === 'false_positive'
  const canSubmit = !disabled && !!reason.trim() && (action === 'comment' || active)
    && (action !== 'assign' || (admin && !!target && target.id !== alert.assignee_id))

  useImperativeHandle(ref, () => ({
    fill(draft) {
      if (!canAct || disabled || reason || target || action !== 'comment' || !draft || draft.length > 2000) return false
      setEditingVersion(alert.row_version)
      setReason(draft)
      document.getElementById('alert-reason')?.focus()
      return true
    },
  }))

  // 刷新启动时的数据可能仍是旧快照。只有新的读取修订成功后才解除冲突锁定。
  useEffect(() => {
    if (!refreshRequest || readRevision === undefined || readRevision === refreshRequest.before) return
    if (refreshRequest.resetAttempt) attempt.current = undefined
    setEditingVersion(alert.row_version)
    setRecovery(undefined); setError(''); setRefreshRequest(undefined)
    setMessage(canAct || claimable ? '已保留输入，请核对最新负责人和状态后再提交。'
      : '已读取最新负责人和状态，当前没有处置权限。')
  }, [refreshRequest, readRevision, alert.row_version, canAct, claimable])

  function refresh() {
    if (pending || loading) return
    setRefreshRequest({ before: readRevision, resetAttempt: !!recovery || !!refreshRequest?.resetAttempt })
    setMessage('')
    onRefresh()
  }

  async function send(kind: string) {
    if (locked.current || disabled) return
    locked.current = true; setPending(true); setError(''); setMessage('')
    const path = kind === 'claim' || kind === 'assign' ? kind : 'actions'
    const values = kind === 'claim' ? {} : kind === 'assign' ? { assignee_id: target?.id, reason } : { action: kind, reason }
    const signature = JSON.stringify({ path, ...values })
    // 网络超时可能发生在事务已提交之后；未改输入的重试沿用原版本、正文和幂等键。
    if (attempt.current?.signature !== signature) attempt.current = {
      signature, body: JSON.stringify({ row_version: alert.row_version, ...values }), key: crypto.randomUUID(),
    }
    try {
      const result = await requestAPI<AlertAction>(`/alerts/${alert.id}/${path}`, {
        method: 'POST', headers: { 'Content-Type': 'application/json', 'Idempotency-Key': attempt.current.key }, body: attempt.current.body,
      }, session.csrf_token)
      attempt.current = undefined
      if (kind !== 'claim') { setEditingVersion(undefined); setReason(''); setTarget(undefined); setAction('comment') }
      setMessage(`${actionNames[result.action]}已保存。`)
      onRefresh()
    } catch (failure) {
      setError(errorMessage(failure))
      if (failure instanceof ApiError) {
        if (failure.status === 403) setRecovery('permission')
        if (failure.status === 409) setRecovery('conflict')
        // 明确拒绝的请求未被受理；网络或服务端异常的结果可能未知，保留原幂等键。
        if (failure.status >= 400 && failure.status < 500 && failure.status !== 403 && failure.status !== 409) attempt.current = undefined
      }
      window.requestAnimationFrame(() => errorRef.current?.focus())
    } finally { locked.current = false; setPending(false) }
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSubmit) return
    if (terminal &&
        !await confirm(<DispositionConfirmation alert={alert} action={action as 'close' | 'false_positive'} reason={reason} />, actionNames[action])) return
    if (action === 'assign' && !await confirm('转派后当前负责人可能失去处置权限。新负责人为 ' + target?.username + '。', '转派负责人')) return
    void send(action)
  }

  const form = <section className="panel" aria-labelledby="disposition-heading">
    <div className="section-heading"><h2 id="disposition-heading" tabIndex={-1}>告警处置</h2><RefreshButton disabled={pending} loading={loading} onClick={canAct || recovery || refreshRequest ? refresh : onRefresh}>{canAct || recovery || refreshRequest ? '刷新状态并保留输入' : '刷新状态'}</RefreshButton></div>
    <p>状态：{alertStatus[alert.status]} · 负责人：{alert.assignee_username || '未认领'}</p>
    {claimable && <Button type="primary" disabled={disabled} onClick={() => void send('claim')}>{pending ? '正在提交…' : '认领此告警'}</Button>}
    {!session.permissions.includes('alerts.act') && <p>审计者可查看证据和处置历史。</p>}
    {session.permissions.includes('alerts.act') && !canAct && <p>{claimable ? '请先认领，再添加备注、关闭或标记误报。' : '仅管理员或当前负责人可处置此告警。'}</p>}
    {changed && !refreshRequest && <Alert type="warning" showIcon title="处置记录已变化，输入已保留。请核对负责人和状态后点击刷新。" />}
    {canAct && <form data-unsaved={!!reason.trim() || !!target} className="business-form" onSubmit={submit}>
      {(active || action !== 'comment') && <div className="field"><label htmlFor="alert-action">处置操作</label><Select id="alert-action" value={action} disabled={pending} onChange={setAction}
          options={[
          { value: 'comment', label: '追加备注' },
          { value: 'close', label: '关闭告警', disabled: !active },
          { value: 'false_positive', label: '标记误报', disabled: !active },
          ...(admin ? [{ value: 'assign', label: '转派负责人', disabled: !active }] : []),
        ]} /></div>}
      {action === 'assign' && admin && <AssigneeSelector selected={target} current={alert.assignee_id} disabled={pending} onSelect={user => { if (!reason && !target) setEditingVersion(alert.row_version); setTarget(user) }} />}
      <div className="field"><label htmlFor="alert-reason">{action === 'comment' ? '备注内容' : '处置理由'}（必填，最多 2000 字符）</label>
        <Input.TextArea id="alert-reason" rows={4} required maxLength={2000} value={reason} disabled={pending} onChange={event => { if (!reason && !target) setEditingVersion(alert.row_version); setReason(event.target.value) }} />
      </div>
      {!active && <p className="muted">{alert.status === 'open' ? '认领后可关闭、标记误报或转派。' : '该告警已进入终态，管理员或原负责人仍可追加备注。'}</p>}
      <div className="form-actions"><Button htmlType="submit" type={claimable ? 'default' : 'primary'} danger={terminal} disabled={!canSubmit}>{pending ? '正在提交…' : actionNames[action]}</Button></div>
    </form>}
    {refreshRequest && <p role="status">{readError ? '读取最新状态失败，输入已保留。请重试刷新。'
      : '正在读取最新负责人和状态，输入已保留。'}</p>}
    {error && <p ref={errorRef} className="error-message" role="alert" tabIndex={-1}>{error}</p>}
    {recovery === 'permission' && <p>请点击“刷新状态并保留输入”，核对当前负责人和处置权限。只有管理员或当前负责人可以继续处置。</p>}
    {recovery === 'conflict' && <p>请先点击“刷新状态并保留输入”，核对最新状态后再决定操作。</p>}
    {message && <Alert showIcon type="info" title={message} />}
  </section>
  return <div>
    {form}
    <ActionHistory key={`${alert.id}:${alert.row_version}`} id={alert.id} />
  </div>
}

function AssigneeSelector({ selected, current, disabled, onSelect }: { selected?: Assignee; current: string; disabled: boolean; onSelect: (user?: Assignee) => void }) {
  const [offset, setOffset] = useState(0)
  const users = useAPI<Page<Assignee>>('/alerts/assignees?limit=25&offset=' + offset)
  return <><div className="field"><label htmlFor="alert-assignee">新负责人（必选）</label><Select id="alert-assignee" disabled={disabled} value={selected?.id} onChange={value => onSelect(users.data?.items.find(item => item.id === value))} placeholder="请选择启用的管理员或分析员"
          options={[
      ...(selected && !users.data?.items.some(item => item.id === selected.id) ? [{ value: selected.id, label: selected.username }] : []),
      ...(users.data?.items ?? []).map(user => ({ value: user.id, disabled: user.id === current,
        label: <>{user.username} · {roleNames[user.role]}{user.id === current ? '（当前负责人）' : ''}</> })),
    ]} /></div><QueryState {...users} />
    {users.data && <PageControls page={users.data} onPage={setOffset} />}
  </>
}

function ActionHistory({ id }: { id: string }) {
  const [offset, setOffset] = useState(0)
  const heading = useRef<HTMLHeadingElement>(null)
  const query = useAPI<Page<AlertAction>>(`/alerts/${id}/actions?limit=10&offset=${offset}`, { refreshAfterPurge: true })
  return <section className="panel disposition-history" aria-labelledby="history-heading">
    <div className="section-heading">
      <h2 id="history-heading" tabIndex={-1} ref={heading}>处置历史</h2>
      {!!query.data?.items.length && <span className="muted">最新在前 · 本地时间</span>}
    </div>
    <QueryState {...query} />
    {query.data && <>{query.data.items.length ? <ol className="disposition-timeline">
      {query.data.items.map(item => <HistoryEntry key={item.id} item={item} />)}
    </ol> : <p className="muted">{offset ? '当前页没有记录。' : '暂无人工处置记录。'}</p>}
      <PageControls page={query.data} onPage={next => {
        setOffset(next)
        heading.current?.focus()
      }} />
    </>}
  </section>
}

const historyIcons = { claim: 'user', assign: 'switch', comment: 'message', close: 'check', false_positive: 'archive' } as const

function HistoryEntry({ item }: { item: AlertAction }) {
  const [expanded, setExpanded] = useState(false)
  const long = item.reason.length > 160 || item.reason.split('\n').length > 4
  const time = formatTime(item.created_at_us)
  const icon = historyIcons[item.action as keyof typeof historyIcons] ?? 'history'
  return <li data-action={item.action}>
    <span className="disposition-icon"><Icon name={icon} size={16} /></span>
    <div className="disposition-actor"><strong>{actionNames[item.action] ?? item.action}</strong>
      <span>{item.actor_username || item.actor_id}</span>
    </div>
    <time title={time}>{time.replace(' 本地时间', '')}</time>
    {(item.from_status !== item.to_status || item.from_assignee_id !== item.to_assignee_id) && <dl>
      {item.from_status !== item.to_status && <div><dt>状态</dt>
        <dd>{alertStatus[item.from_status] ?? item.from_status} → {alertStatus[item.to_status] ?? item.to_status}</dd>
      </div>}
      {item.from_assignee_id !== item.to_assignee_id && <div><dt>负责人</dt>
        <dd>{item.from_assignee_username || item.from_assignee_id || '未认领'} → {item.to_assignee_username || item.to_assignee_id || '未认领'}</dd>
      </div>}
    </dl>}
    {item.reason && <div className="disposition-note">
      <p className={long && !expanded ? 'collapsed-note' : undefined}>{item.reason}</p>
      {long && <button type="button" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
        {expanded ? '收起' : '展开全文'}<Icon name="down" size={14} />
      </button>}
    </div>}
  </li>
}
