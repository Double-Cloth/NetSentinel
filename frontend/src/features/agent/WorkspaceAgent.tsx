import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Button } from 'antd'
import { useMedia } from '../../app/DesignProvider'
import { dataChanged, errorMessage, jsonRequest, requestAPI, useAPI, useLogPurge } from '../../shared/api/business'
import { ApiError } from '../../shared/api/client'
import type { Session } from '../../shared/api/session'
import { Icon } from '../../shared/ui/Icon'
import type { Navigation } from '../../shared/ui/navigation'
import { actionLabels, commit, history, linkTo, type Capabilities, type Context, type Exchange, type Reply, type Skill } from './conversation'
import './agent.css'

type Props = Pick<Navigation, 'onNavigate'> & { session: Session; context?: Context }
type Question = { question: string; skill?: string; context?: Context }
const skillViews = {
  'shift-briefing': { icon: 'home', hint: '查看全局统计' },
  'alert-triage': { icon: 'bell', hint: '排查待处置告警' },
  'task-review': { icon: 'task', hint: '核对任务进度' },
  'source-health': { icon: 'server', hint: '检查日志源状态' },
} as const
const kinds = { alert: '告警', task: '任务', source: '日志源' }
const steps: Record<string, string> = {
  workspace_summary: '汇总工作台', list_alerts: '筛选告警', get_alert: '核对告警', list_tasks: '查询分析任务',
  get_task: '核对分析结果', list_sources: '查询日志源', prepare_alert: '核对告警与权限', prepare_rerun: '核对重跑条件',
}

export function WorkspaceAgent({ session, context, onNavigate }: Props) {
  const [open, setOpen] = useState(false)
  const [resetting, setResetting] = useState(false)
  const [entries, setEntries] = useState<Exchange[]>([])
  const [draft, setDraft] = useState('')
  const [asking, setAsking] = useState<Question>()
  const [retry, setRetry] = useState<Question>()
  const [writing, setWriting] = useState(false)
  const [uncertain, setUncertain] = useState(false)
  const [error, setError] = useState('')
  const current = useRef<AbortController | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDialogElement>(null)
  const input = useRef<HTMLTextAreaElement>(null)
  const log = useRef<HTMLDivElement>(null)
  const latest = useRef<HTMLDivElement>(null)
  const mobile = useMedia('(max-width: 600px), (max-height: 600px)')
  const capabilities = useAPI<Capabilities>('/agent', { enabled: open })
  const info = capabilities.data
  const last = entries.at(-1)
  const pending = last?.proposal && !last.outcome
  const unavailable = !info || !!capabilities.error
  const disabled = !!asking || writing || !!pending || resetting || unavailable
  const canAct = session.permissions.includes('alerts.act')
  const localAction = context?.kind === 'alert' ? '认领当前告警' : '重跑当前任务'
  const example = context?.kind === 'alert' ? '这条告警为什么触发？'
    : context?.kind === 'task' ? '这次分析新增和复用了多少告警？' : '有哪些高危告警需要跟进？'

  useLayoutEffect(() => {
    const dialog = panel.current!
    if (!open) return
    if (mobile) dialog.showModal()
    else dialog.show()
    if (!mobile) input.current?.focus()
    return () => dialog.close()
  }, [open, mobile])

  useLayoutEffect(() => {
    const view = log.current
    if (!open || !view) return
    // 长回复从开头阅读，确认、回执和失败时优先显示可操作区域。
    const answer = latest.current
    if (answer && !asking && !error && !pending && !last?.outcome && !capabilities.error) {
      view.scrollTop += answer.getBoundingClientRect().top - view.getBoundingClientRect().top - 16
    } else {
      view.scrollTop = entries.length || asking || error || capabilities.error ? view.scrollHeight : 0
    }
  }, [open, entries.length, asking, error, pending, last, capabilities.error, unavailable])

  useEffect(() => () => current.current?.abort(), [])
  useLogPurge(entries.length > 0 || !!asking || writing, clear)

  function clear() {
    current.current?.abort()
    current.current = null
    setEntries([])
    setDraft('')
    setAsking(undefined)
    setRetry(undefined)
    setWriting(false)
    setUncertain(false)
    setResetting(false)
    setError('')
  }

  function collapse() {
    setOpen(false)
    setResetting(false)
    trigger.current?.focus()
  }

  async function ask(question: Question) {
    if (disabled || current.current || !question.question) return
    const controller = new AbortController()
    current.current = controller
    setAsking(question)
    setRetry(undefined)
    setError('')
    if (!question.skill) setDraft('')
    try {
      const body = question.skill ? { skill: question.skill, context: question.context }
        : { message: question.question, history: history(entries), context: question.context }
      const response = await requestAPI<Reply>('/agent/chat', {
        ...jsonRequest('POST', body), signal: controller.signal,
      }, session.csrf_token)
      if (controller.signal.aborted) return
      setEntries(previous => [...previous.slice(-29), { ...response, question: question.question, key: crypto.randomUUID() }])
    } catch (failure) {
      if (controller.signal.aborted) return
      setRetry(question)
      setError(failure instanceof ApiError && failure.status === 0
        ? '助手未收到查询结果，请检查网络后重试。' : errorMessage(failure))
      if (!question.skill) setDraft(question.question)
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
    if (!asking.skill) setDraft(asking.question)
    setAsking(undefined)
  }

  function resolve(entry: Exchange, outcome: Exchange['outcome']) {
    setEntries(previous => previous.map(item => item.key === entry.key ? { ...item, outcome } : item))
    setUncertain(false)
    setError('')
  }

  async function confirm(entry: Exchange) {
    if (current.current || !entry.proposal || entry.outcome || entry !== last) return
    const controller = new AbortController()
    current.current = controller
    setError('')
    setWriting(true)
    try {
      const outcome = await commit(entry.proposal, entry.key, session.csrf_token, controller.signal)
      if (controller.signal.aborted) return
      resolve(entry, outcome)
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
      : context?.kind === 'task' && skill.name === 'task-review' ? '查看当前任务' : view?.hint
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
    <dialog id="workspace-agent" ref={panel} className="agent-panel" aria-labelledby="agent-title"
      onCancel={event => { event.preventDefault(); collapse() }}
      onKeyDown={event => {
        if (event.key === 'Escape' && !event.nativeEvent.isComposing) {
          event.preventDefault()
          collapse()
        }
      }}>
      <header className="agent-header">
        <span className="agent-logo"><Icon name="assistant" size={22} /></span>
        <h2 id="agent-title">工作台助手</h2>
        {info && <small>{info.model_available ? info.provider || '智能对话' : '本地技能'}</small>}
        <Button type="text" icon={<Icon name="plus" />} aria-label="新对话" title="新对话"
          disabled={writing || !!asking || (!entries.length && !draft && !error)} onClick={() => setResetting(true)} />
        <Button type="text" icon={<Icon name="close" />} aria-label="收起对话" title="收起对话" onClick={collapse} />
      </header>
      {resetting && <div className="agent-reset actions">
        清空当前对话和草稿？
        <Button size="small" onClick={() => setResetting(false)}>保留</Button>
        <Button size="small" danger onClick={clear} disabled={writing}>清空</Button>
      </div>}
      <div className="agent-log" role="log" aria-label="对话记录" ref={log}>
        {!entries.length && !asking && info && <div className="agent-intro">
          <strong>想先查看什么？</strong>
          <p>{canAct ? '点击技能直接查询本地数据，处置前会请你确认。' : '当前账号仅可查询工作台数据和查看已有调查。'}</p>
          <div className="agent-skills">{info.skills.map(skillButton)}</div>
          {info.model_available && !draft && <div className="agent-examples">
            <strong>试着问</strong>
            {[example, '最近哪些日志源采集失败了？'].map(text => <button type="button" key={text} onClick={() => {
              setDraft(text)
              input.current?.focus()
            }}>{text}<Icon name="right" size={15} /></button>)}
          </div>}
          <details className="agent-tools">
            <summary><Icon name="layers" size={17} />内置 MCP 工具（{info.tools.length}）<Icon name="down" /></summary>
            {info.tools.map(tool => <p key={tool.name}><code>{tool.name}</code><br />{tool.description}</p>)}
          </details>
        </div>}
        {entries.map(entry => <div className="agent-exchange" key={entry.key}>
          <div className="agent-question">{entry.question}</div>
          <div className="agent-answer" ref={entry === last ? latest : undefined}>
            <div className="agent-steps" title={entry.steps.join(' · ')}>
              {entry.steps.length ? <><Icon name="check" size={16} />{[...new Set(entry.steps)].map(name => steps[name] ?? name).join(' · ')}</> : '模型回复'}
            </div>
            <div className="agent-text">{entry.answer}</div>
            {entry.items?.map(item => <a className="agent-link" key={item.kind + item.id} href={linkTo(item)}
              onClick={event => follow(event, linkTo(item))}>
              <span><strong>{kinds[item.kind]} · <code>{item.id.slice(0, 8)}</code></strong>{item.label}</span><Icon name="right" size={15} />
            </a>)}
            {entry.proposal && !entry.outcome && <section className="agent-proposal" aria-label="待确认操作">
              <strong><Icon name="info" />待确认 · {actionLabels[entry.proposal.action]}</strong>
              <code>{entry.proposal.id}</code>
              {entry.proposal.reason && <div className="agent-text">{entry.proposal.reason}</div>}
              {uncertain && <span>请先核对详情。再次提交会复用原请求。</span>}
              <div className="actions">
                <Button disabled={writing} onClick={() => resolve(entry, {
                  text: uncertain ? '已停止重试，提交结果请以详情为准。' : '已取消，未提交操作。',
                })}>{uncertain ? '停止重试' : '取消'}</Button>
                <Button type="primary" danger={['close', 'false_positive'].includes(entry.proposal.action)} loading={writing} disabled={resetting}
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
          <Icon name="clock" size={16} />{asking.skill || !info?.model_available ? '正在查询本地数据…' : '正在等待模型回复…'}
        </span></>}
        {error && <div role="alert" className="agent-failure"><Icon name="error" /><span>{error}</span>
          {retry && <Button disabled={disabled} onClick={() => void ask(retry)}>重试</Button>}
        </div>}
        {capabilities.loading && !info && <span role="status">正在读取可用技能…</span>}
        {capabilities.error && <div role="alert" className="agent-failure"><Icon name="error" /><span>{capabilities.error}</span>
          <Button onClick={capabilities.reload}>重新加载</Button>
        </div>}
      </div>
      <form className="agent-compose" onSubmit={event => { event.preventDefault(); void ask({ question: draft.trim(), context }) }}>
        {info && !info.model_available && <small>{info.unavailable}，可使用本地技能。
          {context && canAct && <Button size="small" type="link" disabled={disabled}
            onClick={() => void ask({ question: localAction, context })}>{localAction}</Button>}
        </small>}
        {!!entries.length && info && !pending && <div className="agent-shortcuts">{info.skills.map(skillButton)}</div>}
        {context && <small>当前{kinds[context.kind]} · <code>{context.id.slice(0, 8)}</code></small>}
        <div className="agent-input">
          <textarea ref={input} aria-label="发消息给工作台助手" aria-describedby="agent-privacy" rows={1} maxLength={1000} readOnly={disabled}
            placeholder={pending ? '请先处理待确认操作' : capabilities.error ? '请重新加载可用技能' : !info ? '正在读取可用技能…'
              : info.model_available ? '询问告警、任务或日志源…' : '输入技能名称，如“值班概览”'}
            value={draft} onChange={event => { setDraft(event.target.value); setRetry(undefined); setError('') }}
            onKeyDown={event => {
              if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) {
                event.preventDefault()
                if (!disabled) event.currentTarget.form?.requestSubmit()
              }
            }} />
          {asking ? <Button onClick={stop}>停止</Button>
            : <Button type="primary" htmlType="submit" aria-label="发送消息" icon={<Icon name="send" />} disabled={disabled || !draft.trim()} />}
        </div>
        <small className="agent-keyboard">{pending ? '请核对操作和对象编号，确认后才会提交。' : 'Enter 发送 · Shift + Enter 换行'}</small>
        <small id="agent-privacy"><Icon name="lock" size={14} />{info?.model_available
          ? '消息和查询摘要会发给模型，勿输入密钥或日志原文。' : '对话只保留在当前页面，刷新后清空。'}</small>
      </form>
    </dialog>
  </>
}
