import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Button } from 'antd'
import { useMedia } from '../../app/DesignProvider'
import { dataChanged, errorMessage, formatTime, jsonRequest, requestAPI, useAPI, useLogPurge, type Page } from '../../shared/api/business'
import { ApiError } from '../../shared/api/client'
import type { Session } from '../../shared/api/session'
import { Icon } from '../../shared/ui/Icon'
import type { Navigation } from '../../shared/ui/navigation'
import { actionLabels, batchSummary, canConfirm, canConfirmBatch, commit, commitBatch, linkTo, restore, type Capabilities, type Context, type Conversation, type ConversationInfo, type Exchange, type Reply, type Skill } from './conversation'
import { AlertBatchCard } from './AlertBatchCard'
import { ConversationHistory } from './ConversationHistory'
import './agent.css'

type Props = Pick<Navigation, 'onNavigate'> & { session: Session; context?: Context }
type Question = { question: string; skill?: string; context?: Context; shortcut?: boolean }
const skillViews = {
  'shift-briefing': { icon: 'home', hint: '查看全局统计' },
  'alert-triage': { icon: 'bell', hint: '排查待处置告警' },
  'task-review': { icon: 'task', hint: '核对任务进度' },
  'source-health': { icon: 'server', hint: '检查日志源状态' },
  'alert-batch': { icon: 'layers', hint: '勾选最近 5 条待认领告警' },
} as const
const kinds = { alert: '告警', task: '任务', source: '日志源' }
const archivePath = '/agent/conversations'
const shortcuts = [
  ['我的告警', 'list_alerts'], ['高危告警', 'list_alerts'], ['失败任务', 'list_tasks'], ['采集失败', 'list_sources'],
] as const
const steps: Record<string, string> = {
  workspace_summary: '汇总工作台', list_alerts: '筛选告警', get_alert: '核对告警', list_tasks: '查询分析任务',
  get_task: '核对分析结果', list_sources: '查询日志源', prepare_alert: '核对告警与权限', prepare_rerun: '核对重跑条件',
  alert_history: '查询处置历史', task_alerts: '查询关联告警', get_source: '核对采集记录',
  prepare_source_retry: '核对采集条件', prepare_source_test: '核对连接测试权限',
  prepare_alert_batch: '核对批量处置条件',
}

export function WorkspaceAgent({ session, context, onNavigate }: Props) {
  const [open, setOpen] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const [showHistory, setShowHistory] = useState(false)
  const [offset, setOffset] = useState(0)
  const [thread, setThread] = useState<ConversationInfo>()
  // 首次打开时恢复最近一次对话，之后由用户选择。空字符串表示无需加载。
  const [loadID, setLoadID] = useState<string>()
  const [archiveError, setArchiveError] = useState('')
  const [deleting, setDeleting] = useState(false)
  const drafts = useRef(new Map<string, string>())
  const newID = useRef('')
  const [entries, setEntries] = useState<Exchange[]>([])
  const [draft, setDraft] = useState('')
  const [asking, setAsking] = useState<Question>()
  const [retry, setRetry] = useState<Question>()
  const [writing, setWriting] = useState(false)
  const [uncertain, setUncertain] = useState(false)
  const [error, setError] = useState('')
  const [conflict, setConflict] = useState(false)
  const current = useRef<AbortController | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLTextAreaElement>(null)
  const log = useRef<HTMLDivElement>(null)
  const latest = useRef<HTMLDivElement>(null)
  const mobile = useMedia('(max-width: 600px), (max-height: 600px)')
  const wide = expanded && !mobile
  const historyVisible = wide || showHistory
  const overlay = showHistory && !wide
  const capabilities = useAPI<Capabilities>('/agent', { enabled: open })
  const list = useAPI<Page<ConversationInfo>>(archivePath + '?limit=20&offset=' + offset,
    { enabled: open && (historyVisible || loadID === undefined), refreshAfterPurge: true })
  const detailID = loadID ?? list.data?.items[0]?.id
  const detail = useAPI<Conversation>(archivePath + '/' + detailID, { enabled: open && !!detailID, refreshAfterPurge: true })
  const restoring = loadID !== ''
  const loadError = detailID ? detail.error : loadID === undefined ? list.error : undefined
  const info = capabilities.data
  const last = entries.at(-1)
  const pending = !!(last?.proposal || last?.batch) && !last.outcome
  const unavailable = !info || !!capabilities.error
  const busy = !!asking || writing || !!pending || deleting
  const disabled = busy || restoring || unavailable || conflict
  const confirmable = !!last && !!info && !unavailable && (last.batch
    ? canConfirmBatch(last, session.permissions, info)
    : !!last.proposal && canConfirm(last.proposal, session.permissions, info))
  const can = (name: string) => info?.tools.some(tool => tool.name === name)
  const canAct = can('prepare_alert')
  const commands = context?.kind === 'source'
    ? [can('prepare_source_test') && '测试当前连接', can('prepare_source_retry') && '重试当前采集']
    : context?.kind === 'task' ? [can('task_alerts') && '查看任务告警', can('prepare_rerun') && '重跑当前任务']
      : context?.kind === 'alert' ? [can('alert_history') && '查看处置历史', canAct && session.permissions.includes('alerts.claim') && '认领当前告警'] : []
  const example = context?.kind === 'alert' ? '这条告警为什么触发？'
    : context?.kind === 'task' ? '这次分析新增和复用了多少告警？'
      : context?.kind === 'source' ? '这个日志源最近采集情况如何？' : '有哪些高危告警需要跟进？'

  useLayoutEffect(() => {
    const dialog = panel.current!
    if (!open) return
    if (mobile || wide) dialog.showModal()
    else dialog.show()
    if (!mobile) input.current?.focus()
    return () => dialog.close()
  }, [open, mobile, wide])

  useEffect(() => {
    if (loadID === undefined && list.data && !detailID) setLoadID('')
    if (!detailID || detail.data?.id !== detailID || detail.error) return
    const { id, title, row_version, updated_at_us } = detail.data
    setThread({ id, title, row_version, updated_at_us })
    setEntries(restore(detail.data))
    setDraft(drafts.current.get(id) ?? '')
    setLoadID('')
    setError('')
    setConflict(false)
    setRetry(undefined)
  }, [loadID, list.data, detailID, detail.data, detail.error])

  useLayoutEffect(() => {
    if (open && !overlay && !mobile && !restoring) input.current?.focus()
  }, [open, overlay, mobile, restoring, thread?.id])

  useLayoutEffect(() => {
    const view = log.current
    if (!open || !view) return
    // 长回复从开头阅读，确认、回执和失败时优先显示可操作区域。
    const answer = latest.current
    if (answer && !asking && !error && (!pending || last?.batch && !last.results) && !last?.outcome && !capabilities.error) {
      view.scrollTop += answer.getBoundingClientRect().top - view.getBoundingClientRect().top - 16
    } else {
      view.scrollTop = entries.length || asking || error || capabilities.error ? view.scrollHeight : 0
    }
  }, [open, overlay, entries.length, asking, error, pending, last, capabilities.error, unavailable])

  useEffect(() => () => current.current?.abort(), [])
  useLogPurge(true, () => {
    drafts.current.clear()
    clear()
    setOffset(0)
    setArchiveError('')
    setDeleting(false)
  })

  function clear() {
    current.current?.abort()
    current.current = null
    newID.current = ''
    setThread(undefined)
    setLoadID('')
    setEntries([])
    setDraft('')
    setAsking(undefined)
    setRetry(undefined)
    setWriting(false)
    setUncertain(false)
    setError('')
    setConflict(false)
  }

  function select(id: string) {
    if (busy) return
    drafts.current.set(thread?.id ?? '', draft)
    setShowHistory(false)
    setArchiveError('')
    if (id) setLoadID(id)
    else {
      clear()
      setDraft(drafts.current.get('') ?? '')
    }
  }

  async function remove(item: ConversationInfo) {
    if (busy || current.current || (restoring && !loadError)) return false
    const controller = new AbortController()
    current.current = controller
    setDeleting(true)
    setArchiveError('')
    try {
      await requestAPI(archivePath + '/' + item.id, {
        ...jsonRequest('DELETE', { row_version: item.row_version }), signal: controller.signal,
      }, session.csrf_token)
      if (controller.signal.aborted) return false
      drafts.current.delete(item.id)
      if (thread?.id === item.id) {
        setEntries([])
        setThread(undefined)
        setDraft(drafts.current.get('') ?? '')
        setError('')
        setConflict(false)
        setRetry(undefined)
      }
      if (list.data?.items.length === 1 && offset) setOffset(offset - list.data.limit)
      else list.reload()
      return true
    } catch (failure) {
      if (!controller.signal.aborted) setArchiveError(errorMessage(failure))
      return false
    } finally {
      if (current.current === controller) {
        current.current = null
        setDeleting(false)
      }
    }
  }

  function collapse() {
    setOpen(false)
    setShowHistory(false)
    trigger.current?.focus()
  }

  function escape() {
    // 删除期间两个按钮都被禁用，原生 dialog 仍可能收到从外层发起的取消事件。
    if (deleting) return
    if (overlay) setShowHistory(false)
    else if (wide) setExpanded(false)
    else collapse()
  }

  async function ask(question: Question) {
    if (disabled || current.current || !question.question) return
    const controller = new AbortController()
    current.current = controller
    setAsking(question)
    setRetry(undefined)
    setError('')
    setConflict(false)
    if (!question.skill && !question.shortcut) setDraft('')
    try {
      if (!thread && !newID.current) newID.current = crypto.randomUUID()
      const body = {
        conversation: { id: thread?.id ?? newID.current, row_version: thread?.row_version ?? 0 },
        context: question.context,
        ...(question.skill ? { skill: question.skill } : { message: question.question }),
      }
      const { conversation, ...response } = await requestAPI<Reply & { conversation: ConversationInfo }>('/agent/chat', {
        ...jsonRequest('POST', body), signal: controller.signal,
      }, session.csrf_token)
      if (controller.signal.aborted) return
      if (!thread) drafts.current.delete('')
      newID.current = ''
      setThread(conversation)
      if (offset) setOffset(0)
      else if (historyVisible) list.reload()
      setEntries(previous => [...previous.slice(-29), {
        ...response, question: question.question, key: crypto.randomUUID(), created_at_us: conversation.updated_at_us,
      }])
    } catch (failure) {
      if (controller.signal.aborted) return
      const changed = failure instanceof ApiError && failure.status === 409
      setConflict(changed)
      setRetry(changed ? undefined : question)
      setError(failure instanceof ApiError && failure.status === 0
        ? '助手未收到查询结果，请检查网络后重试。' : errorMessage(failure))
      if (!question.skill && !question.shortcut) setDraft(question.question)
    } finally {
      if (current.current === controller) {
        current.current = null
        setAsking(undefined)
      }
    }
  }

  function stop() {
    if (!asking) return
    current.current?.abort()
    current.current = null
    if (!asking.skill && !asking.shortcut) setDraft(asking.question)
    setAsking(undefined)
  }

  function resolve(entry: Exchange, outcome: Exchange['outcome']) {
    setEntries(previous => previous.map(item => item.key === entry.key ? { ...item, outcome } : item))
    setUncertain(false)
    setError('')
  }

  async function confirm(entry: Exchange, selected: string[] = []) {
    if (current.current || !confirmable || entry.outcome || entry !== last) return
    const controller = new AbortController()
    current.current = controller
    setError('')
    setWriting(true)
    try {
      if (entry.batch) {
        if (!selected.length) return
        const results = await commitBatch(entry.batch, selected, entry.results ?? [], entry.key, session.csrf_token, controller.signal)
        if (controller.signal.aborted) return
        const outcome = results.some(row => row.state === 'retry') ? undefined : { text: batchSummary(results) }
        setEntries(previous => previous.map(item => item.key === entry.key ? { ...item, results, outcome } : item))
      } else if (entry.proposal) {
        const outcome = await commit(entry.proposal, entry.key, session.csrf_token, controller.signal)
        if (controller.signal.aborted) return
        resolve(entry, outcome)
      }
      window.dispatchEvent(new Event(dataChanged))
    } catch (failure) {
      if (controller.signal.aborted) return
      // 传输中断后保留原键，版本或权限冲突则废弃这次预览。
      if (failure instanceof ApiError && failure.status >= 400 && failure.status < 500 && ![408, 429].includes(failure.status)) {
        resolve(entry, { text: '请重新查询并核对后再操作。' })
      } else setUncertain(true)
      setError(errorMessage(failure))
    } finally {
      if (current.current === controller) {
        current.current = null
        setWriting(false)
      }
    }
  }

  const follow: Navigation['onNavigate'] = (event, path) => {
    onNavigate(event, path)
    if (event.defaultPrevented) setOpen(false)
  }

  function skillButton(skill: Skill) {
    const view = skillViews[skill.name as keyof typeof skillViews]
    const hint = context?.kind === 'alert' && skill.name === 'alert-triage' ? '核对当前告警'
      : context?.kind === 'task' && skill.name === 'task-review' ? '查看当前任务'
        : context?.kind === 'source' && skill.name === 'source-health' ? '查看采集记录' : view?.hint
    return <button key={skill.name} type="button" disabled={disabled} title={skill.description} aria-label={skill.title}
      onClick={() => void ask({ skill: skill.name, question: skill.title, context })}>
      {!entries.length && <span className="agent-skill-icon"><Icon name={view?.icon ?? 'layers'} size={21} /></span>}
      <span>{skill.title}{!entries.length && hint && <small>{hint}</small>}</span>
    </button>
  }

  return <>
    <button type="button" className="agent-trigger" ref={trigger} aria-expanded={open} aria-controls="workspace-agent"
      aria-label={open ? '收起工作台助手' : '打开工作台助手'} title="工作台助手" onClick={() => open ? collapse() : setOpen(true)}>
      <Icon name={open ? 'down' : 'assistant'} size={26} />
      {!open && pending && <span className="agent-attention" aria-label="有待确认操作" />}
    </button>
    <dialog id="workspace-agent" ref={panel} className={'agent-panel' + (wide ? ' agent-expanded' : '')} aria-labelledby="agent-title"
      onCancel={event => { event.preventDefault(); escape() }}
      onKeyDown={event => {
        if (event.key === 'Escape' && !event.nativeEvent.isComposing) {
          event.preventDefault()
          escape()
        }
      }}>
      <header className="agent-header">
        <span className="agent-logo"><Icon name="assistant" size={22} /></span>
        <div className="agent-heading">
          <h2 id="agent-title">工作台助手</h2>
          {info && !info.model_available && <small>本地技能</small>}
        </div>
        {!wide && <Button type="text" icon={<Icon name="history" />} aria-label={overlay ? '返回对话' : '历史对话'}
          title={overlay ? '返回对话' : '历史对话'} aria-expanded={overlay} disabled={busy}
          onClick={() => { setShowHistory(!showHistory); setArchiveError('') }} />}
        <Button type="text" icon={<Icon name="plus" />} aria-label="新对话" title="新对话"
          disabled={busy || (!thread && !restoring && !overlay && !error)} onClick={() => select('')}>{wide && '新对话'}</Button>
        {!mobile && <Button type="text" icon={<Icon name={wide ? 'shrink' : 'expand'} />}
          aria-label={wide ? '还原对话' : '展开对话'} title={wide ? '还原对话' : '展开对话'}
          onClick={() => { setShowHistory(false); setExpanded(!wide) }} />}
        <Button type="text" icon={<Icon name="close" />} aria-label="收起对话" title="收起对话" onClick={collapse} />
      </header>
      <div className="agent-body">
        {open && historyVisible && <ConversationHistory active={thread?.id} overlay={overlay} page={list.data} loading={list.loading} disabled={busy || (restoring && !loadError)}
          error={archiveError || list.error} reload={() => { setArchiveError(''); list.reload() }} onPage={setOffset} onSelect={select} onDelete={remove} />}
        <div className="agent-chat" hidden={overlay}>
          <div className="agent-log" role="log" aria-label="对话记录" ref={log}>
            {restoring && (loadError ? <div className="agent-failure" role="alert">
              <span>{loadError}</span>
              <Button onClick={detailID ? detail.reload : list.reload}>重试</Button>
              <Button onClick={() => setLoadID('')}>返回</Button>
            </div> : <span role="status">正在读取对话…</span>)}
            {!restoring && !entries.length && !asking && info && <div className="agent-intro">
              <strong>想先查看什么？</strong>
              <p>{canAct ? '选择技能查询本地数据，操作前会请你确认。' : '当前账号仅可查询工作台数据和查看已有调查。'}</p>
              <div className="agent-skills">{info.skills.map(skillButton)}</div>
              <div className="agent-shortcuts" aria-label="快捷查询">
                {shortcuts.map(([text, tool]) => can(tool) && <button type="button" key={text} disabled={disabled}
                  onClick={() => void ask({ question: text, context, shortcut: true })}>{text}</button>)}
              </div>
              {info.model_available && !draft && <div className="agent-examples">
                <strong>试着问</strong>
                {[example, '最近哪些日志源采集失败了？'].map(text => <button type="button" key={text} disabled={disabled} onClick={() => {
                  setDraft(text)
                  input.current?.focus()
                }}>{text}<Icon name="right" size={15} /></button>)}
              </div>}
              <details className="agent-tools">
                <summary><Icon name="layers" size={17} />内置 MCP 工具（{info.tools.length}）<Icon name="down" /></summary>
                {info.tools.map(tool => <p key={tool.name}><code>{tool.name}</code><br />{tool.description}</p>)}
              </details>
            </div>}
            {!restoring && entries.map(entry => <div className="agent-exchange" key={entry.key}>
              <div className="agent-question">{entry.question}</div>
              <div className="agent-answer" ref={entry === last ? latest : undefined}>
                <div className="agent-steps" title={entry.steps.join(' · ')}>
                  {entry.steps.length ? <><Icon name="check" size={16} />{[...new Set(entry.steps)].map(name => steps[name] ?? name).join(' · ')}</> : '模型回复'}
                  <time title={formatTime(entry.created_at_us)}>{formatTime(entry.created_at_us).slice(5, 16)}</time>
                </div>
                <div className="agent-text">{entry.answer}</div>
                {entry.batch ? <AlertBatchCard entry={entry} batch={entry.batch} writing={writing} enabled={entry === last && confirmable}
                  onNavigate={follow} onSubmit={selected => void confirm(entry, selected)} onCancel={() => resolve(entry, {
                    text: entry.results ? batchSummary(entry.results) + '已停止重试，请核对详情。' : '已取消，未提交操作。',
                  })} /> : entry.items?.map(item => <a className="agent-link" key={item.kind + item.id} href={linkTo(item)}
                  onClick={event => follow(event, linkTo(item))}>
                  <span><strong>{kinds[item.kind]} · <code>{item.id.slice(0, 8)}</code></strong>{item.label}</span><Icon name="right" size={15} />
                </a>)}
                {entry === last && !entry.batch && !entry.proposal && can('prepare_alert_batch') &&
                  !!entry.items?.length && entry.items.every(item => item.kind === 'alert') &&
                  entry.steps.some(step => step === 'list_alerts' || step === 'task_alerts') &&
                  !entry.steps.includes('prepare_alert_batch') &&
                  <Button className="agent-batch-shortcut" disabled={disabled}
                    onClick={() => void ask({ question: '认领这些告警', shortcut: true })}>认领这些告警</Button>}
                {entry.proposal && !entry.outcome && <section className="agent-proposal" aria-label="待确认操作">
                  <strong><Icon name="info" />待确认 · {actionLabels[entry.proposal.action]}</strong>
                  <code>{entry.proposal.id}</code>
                  {entry.proposal.reason && <div className="agent-text">{entry.proposal.reason}</div>}
                  {uncertain && <span>请先核对详情。再次提交会复用原请求。</span>}
                  <div className="actions">
                    <Button disabled={writing} onClick={() => resolve(entry, {
                      text: uncertain ? '已停止重试，提交结果请以详情为准。' : '已取消，未提交操作。',
                    })}>{uncertain ? '停止重试' : '取消'}</Button>
                    <Button type="primary" danger={['close', 'false_positive'].includes(entry.proposal.action)} loading={writing} disabled={!confirmable}
                      onClick={() => void confirm(entry)}>确认{actionLabels[entry.proposal.action]}</Button>
                  </div>
                </section>}
                {entry.outcome && <div role="status" className="agent-outcome">{entry.outcome.text}
                  {entry.outcome.target && <a href={linkTo(entry.outcome.target)}
                    onClick={event => follow(event, linkTo(entry.outcome!.target!))}>查看详情</a>}
                </div>}
              </div>
            </div>)}
            {asking && <><div className="agent-question">{asking.question}</div><span role="status" className="agent-steps">
              <Icon name="clock" size={16} />{asking.skill || asking.shortcut || !info?.model_available ? '正在查询本地数据…' : '正在等待模型回复…'}
            </span></>}
            {!restoring && error && <div role="alert" className="agent-failure"><Icon name="error" /><span>{error}</span>
              {retry && <Button disabled={disabled} onClick={() => void ask(retry)}>重试</Button>}
              {conflict && <Button disabled={busy} onClick={() => select(thread?.id ?? newID.current)}>重新打开</Button>}
            </div>}
            {capabilities.loading && !info && <span role="status">正在读取可用技能…</span>}
            {capabilities.error && <div role="alert" className="agent-failure"><Icon name="error" /><span>{capabilities.error}</span>
              <Button onClick={capabilities.reload}>重新加载</Button>
            </div>}
          </div>
          <form className="agent-compose" onSubmit={event => { event.preventDefault(); void ask({ question: draft.trim(), context }) }}>
            {!!entries.length && info && !pending && !restoring && <div className="agent-shortcuts">{info.skills.map(skillButton)}</div>}
            {context && !pending && <div className="agent-context"><small>当前{kinds[context.kind]} · <code>{context.id.slice(0, 8)}</code></small>
              {commands.map(command => command && <Button key={command} size="small" type="link" disabled={disabled}
                onClick={() => void ask({ question: command, context, shortcut: true })}>{command}</Button>)}
            </div>}
            <div className="agent-input">
              <textarea ref={input} aria-label="发消息给工作台助手" aria-describedby="agent-privacy" rows={1} maxLength={1000} readOnly={disabled}
                placeholder={pending ? '请先处理待确认操作' : capabilities.error ? '请重新加载可用技能' : !info ? '正在读取可用技能…' : restoring ? '正在读取对话…'
                  : info.model_available ? '询问告警、任务或日志源…' : '输入技能名称，如“值班概览”'}
                value={draft} onChange={event => { setDraft(event.target.value); setRetry(undefined); if (!conflict) setError('') }}
                onKeyDown={event => {
                  if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
                    event.preventDefault()
                    if (!disabled) event.currentTarget.form?.requestSubmit()
                  }
                }} />
              {asking ? <Button onClick={stop}>停止</Button>
                : <Button type="primary" htmlType="submit" aria-label="发送消息" icon={<Icon name="send" />} disabled={disabled || !draft.trim()} />}
            </div>
            <small id="agent-privacy"><Icon name="lock" size={14} />{info?.model_available
              ? '对话按账号保存。模型可见消息，勿填敏感信息。'
              : info ? info.unavailable + '，对话仅保存在本平台。' : '对话按账号保存，请勿输入敏感信息。'}</small>
          </form>
        </div>
      </div>
    </dialog>
  </>
}
