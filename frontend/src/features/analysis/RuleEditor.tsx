import { describeRule } from './explainFinding'
import { Alert, Button, Input, Radio, Select } from 'antd'
import { useConfirm } from '../../shared/ui/useConfirm'
import { SandboxPanel } from './SandboxPanel'
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { ApiError, decodeExactJSON } from '../../shared/api/client'
import { errorMessage, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { QueryState } from '../../shared/ui/QueryState'
import type { Navigation } from '../../shared/ui/navigation'
import { draftTemplate } from './ruleSpec'
import { RuleFields } from './RuleFields'
import { examples, readFormSpec } from './ruleForm'
import type { Draft, PublishedRule } from './types'

type EditorProps = { session: Session; id?: string } & Navigation
type Validation = { rule_id: string; spec_hash: string }
type EditableDraft = Draft & { published?: PublishedRule }

async function loadDraft(id: string, signal?: AbortSignal): Promise<EditableDraft> {
  // drafts 是旧版草稿列表路径，同时也是允许使用的规则 ID。
  if (id === 'drafts') {
    const draft = await requestAPI<Draft>('/rules/drafts/draft', { signal }, undefined, decodeExactJSON).catch(error => {
      if (!(error instanceof ApiError) || error.status !== 404) throw error
      return undefined
    })
    if (draft && !draft.row_version) return draft
    const history = await requestAPI<Page<PublishedRule>>('/rules/drafts/versions?limit=1', { signal }, undefined, decodeExactJSON)
    const published = history.items[0]
    return draft ? { ...draft, published } : {
      published, rule_id: id, row_version: published.row_version, draft_revision: 0, spec: published.snapshot.spec,
    }
  }
  const detail = await requestAPI<(PublishedRule & { draft?: Draft }) | { draft: Draft }>('/rules/' + id, { signal }, undefined, decodeExactJSON)
  if ('snapshot' in detail) {
    const draft = detail.draft ?? { rule_id: id, row_version: detail.row_version, draft_revision: 0, spec: detail.snapshot.spec }
    return { ...draft, published: detail }
  }
  return detail.draft
}

export function RuleEditor({ session, id, onNavigate, go }: EditorProps) {
  const allowed = session.permissions.includes('rules.validate')
  const canDraft = session.permissions.includes('rules.draft')
  const load = useCallback(async (signal: AbortSignal): Promise<EditableDraft> => {
    if (!id) throw new ApiError('缺少规则编号。', 422)
    if (canDraft) return loadDraft(id, signal)
    const page = await requestAPI<Page<PublishedRule>>('/rules/' + id + '/versions?limit=1', { signal }, undefined, decodeExactJSON)
    const rule = page.items[0]
    if (!rule) throw new ApiError('规则没有已发布版本。', 404)
    return { rule_id: id, draft_revision: 0, row_version: rule.row_version, spec: rule.snapshot.spec }
  }, [id, canDraft])
  const query = useAPI('/rules/' + id, { enabled: !!id && allowed, load })
  if (!allowed) return <p>当前角色仅可访问已发布版本。</p>
  return <>
    {id && <QueryState {...query} retry={query.reload} />}
    {(!id || query.data) && <DraftForm session={session} initial={query.data} go={go} onNavigate={onNavigate} onSaved={query.reload} />}
  </>
}

const prettyJSON = (value: unknown) => JSON.stringify(value, null, 2)

export function DraftForm({ session, initial, go, onNavigate, onCancel, keepOpen, onSaved }: Omit<EditorProps, 'id'> & {
  initial?: EditableDraft; onCancel?: () => void; keepOpen?: boolean; onSaved?: () => void
}) {
  const confirm = useConfirm()
  const [saved, setSaved] = useState(initial)
  const baseline = useMemo(() => prettyJSON(saved?.spec ?? draftTemplate('count')), [saved])
  const [raw, setRaw] = useState(baseline)
  const [json, setJSON] = useState(() => !readFormSpec(baseline))
  const spec = useMemo(() => json ? undefined : readFormSpec(raw), [raw, json])
  const [pending, setPending] = useState(false)
  const [invalid, setInvalid] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [conflictID, setConflictID] = useState('')
  const [published, setPublished] = useState(initial?.published)
  const errorRef = useRef<HTMLParagraphElement>(null)
  const resultRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (message) resultRef.current?.scrollIntoView({ block: 'nearest' })
    if (error) errorRef.current?.scrollIntoView({ block: 'nearest' })
  }, [message, error])
  const dirty = raw !== baseline
  // 未修改的表单跟进服务端修订，正在编辑时保留原文和原并发版本。
  const revision = initial && initial.row_version + ':' + initial.draft_revision
  const [seen, setSeen] = useState(revision)
  if (initial && revision !== seen && !pending) {
    setSeen(revision)
    if (saved && (initial.row_version !== saved.row_version || initial.draft_revision !== saved.draft_revision)) {
      if (dirty) {
        setConflictID(initial.rule_id)
        setError('服务器上的规则已变化。已保留输入，请读取最新修订并核对。')
      } else {
        const next = prettyJSON(initial.spec)
        setSaved(initial)
        setPublished(initial.published)
        setRaw(next)
        setJSON(!readFormSpec(next))
        setConflictID('')
        setError('')
        setInvalid(false)
        setMessage('')
      }
    }
  }
  const canSave = session.permissions.includes('rules.draft')
  const canPublish = session.permissions.includes('rules.publish')
  const publishedRevision = published?.draft_revision === saved?.draft_revision && !!published
  const readyToPublish = canPublish && !!saved?.draft_revision && !dirty && !conflictID && !publishedRevision
  const latestURL = published && '/rules/' + published.rule_id + '/versions/' + published.snapshot.version

  async function act(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const submitter = (event.nativeEvent as SubmitEvent).submitter
    const action = submitter instanceof HTMLButtonElement ? submitter.value : 'validate'
    let id = saved?.rule_id ?? ''
    setError(''); setMessage(''); setInvalid(false); setPending(true)
    try {
      if (action === 'publish') {
        if (!readyToPublish || !saved) return
        if (!await confirm('规则 ' + id + ' 的草稿修订 ' + saved.draft_revision + ' 发布后，使用该规则的新任务会自动切换到新版本。确定发布吗？', '发布修订', false)) return
        const result = await requestAPI<PublishedRule>('/rules/' + id + '/publish',
          jsonRequest('POST', { draft_revision: saved.draft_revision, row_version: saved.row_version }), session.csrf_token, decodeExactJSON)
        setSaved({ ...saved, row_version: result.row_version }); setPublished(result); onSaved?.()
        setMessage(id + ' 的修订 ' + saved.draft_revision + ' 已发布为 v' + result.snapshot.version + '。')
        return
      }
      const validated = await requestAPI<Validation>('/rules/validate',
        { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: raw }, session.csrf_token)
      id = validated.rule_id
      if (action !== 'save' || !canSave) {
        setMessage('规则校验通过。' + describeRule(decodeExactJSON(raw) as PublishedRule['snapshot']['spec']))
        return
      }
      if (saved && id !== saved.rule_id) {
        setInvalid(true); setError('编辑现有草稿时请保留原规则 ID。创建其他规则请使用“新建草稿”。')
        return
      }
      const revision = saved?.draft_revision ?? 0
      const result = await requestAPI<Draft>('/rules/' + id + '/draft', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' },
        body: '{"draft_revision":' + revision + ',"spec":' + raw + '}',
      }, session.csrf_token, decodeExactJSON)
      if (!initial && !keepOpen) { go('/rules/' + id + '/edit'); return }
      onSaved?.()
      setSaved(result); setRaw(prettyJSON(result.spec)); setConflictID('')
      setMessage(id + ' 草稿修订 ' + result.draft_revision + ' 已保存。')
    } catch (failure) {
      setError(errorMessage(failure))
      setInvalid(failure instanceof ApiError && failure.status === 422)
      if (failure instanceof ApiError && failure.status === 409) setConflictID(id)
      window.requestAnimationFrame(() => {
        if (!spec && failure instanceof ApiError && failure.status === 422) document.getElementById('rule-json')?.focus()
        else errorRef.current?.focus()
      })
    } finally { setPending(false) }
  }

  async function refreshConflict() {
    setPending(true)
    try {
      const latest = await loadDraft(conflictID)
      setSaved(latest); setConflictID(''); setError(''); setPublished(latest.published)
      setMessage('已读取最新修订，已保留你的输入。请核对服务器草稿后再保存或发布。')
    } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }

  function change(value: string) {
    setRaw(value); setMessage(''); setInvalid(false)
    if (!conflictID) setError('')
  }

  async function applyExample(index: number) {
    const example = examples[index]
    let current: { rule_id?: string; name?: string } | undefined
    try { current = JSON.parse(raw) } catch { /* 不完整的原文需确认整段替换。 */ }
    const id = typeof current?.rule_id === 'string' ? current.rule_id : ''
    const name = typeof current?.name === 'string' && !examples.some(item => item.label === current?.name) ? current.name : ''
    const warning = id || name ? '保留已填写的规则 ID 和自定义名称，其余内容将被替换。' : '当前内容将全部替换。'
    if (dirty && !await confirm(warning + example.hint, '套用示例')) return
    change(prettyJSON({ ...example.spec, rule_id: id, name: name || example.label }))
    setError(''); setConflictID('')
  }

  const sandbox = session.permissions.includes('rules.sandbox') && <SandboxPanel raw={raw} session={session} onNavigate={onNavigate} />
  const heading = saved ? saved.rule_id + (canSave ? ' · 编辑草稿' : ' · 候选规则') : canSave ? '新建规则草稿' : '校验并试跑'
  return <><section className={onCancel ? 'draft-dialog' : 'panel'} aria-label={heading}>
    {!onCancel && <h2>{heading}</h2>}
    <form id="rule-form" data-unsaved={dirty} aria-busy={pending} inert={pending} className="business-form rule-form"
      method="post" action="/api/v1/rules/validate" onSubmit={act}>
      <div className="field-heading">
        <Radio.Group className="setup-modes" optionType="button" value={spec ? 'form' : 'json'} aria-label="编辑方式"
          onChange={event => {
            if (event.target.value === 'form' && !readFormSpec(raw)) {
              setError('这段 JSON 不完整或包含表单无法表示的条件。原文已保留，可直接校验、试跑或保存。')
              return
            }
            setJSON(event.target.value === 'json')
            if (!conflictID) setError('')
          }}>
          <Radio.Button value="form">表单配置</Radio.Button>
          <Radio.Button value="json">编辑 JSON</Radio.Button>
        </Radio.Group>
        {!saved && <Select className="rule-examples" aria-label="快捷示例" placeholder="快捷示例 · 选择后填入规则"
          virtual={false} value={null} onChange={value => void applyExample(Number(value))}
          options={examples.map(({ label, hint }, value) => ({ value, label, hint }))}
          optionRender={({ data }) => <div className="rule-example"><strong>{data.label}</strong><small>{data.hint}</small></div>} />}
        {dirty && <Button type="text" disabled={pending} onClick={async () => {
          if (!await confirm('放弃本次修改并恢复到' + (saved ? '已读取的版本' : '起始模板') + '？', '放弃修改')) return
          change(baseline); setConflictID(''); setError('')
        }}>{saved ? '恢复原稿' : '恢复模板'}</Button>}
      </div>
      {published && <p>已发布版本的检测方式　{describeRule(published.snapshot.spec)}</p>}
      {saved && <p>当前草稿修订 {saved.draft_revision || '尚未保存'}。</p>}
      {spec ? <RuleFields spec={spec} locked={!!saved && canSave} onChange={value => change(prettyJSON(value))} />
        : <div className="field">
          <label htmlFor="rule-json">规则 JSON（必填）</label>
          <small>直接编辑完整规则，支持嵌套条件和集合。校验、试跑和保存都使用当前原文。</small>
          <Input.TextArea id="rule-json" name="spec" rows={16} required disabled={pending} spellCheck={false} value={raw}
            aria-invalid={invalid || undefined} aria-describedby={invalid ? 'draft-error' : undefined}
            onChange={event => change(event.target.value)} />
        </div>}
      {canPublish && saved && dirty && <span className="muted">先保存修改，再发布对应修订。</span>}
      <p id="draft-error" ref={errorRef} tabIndex={-1} role="alert" className="error-message">{error}</p>
      {conflictID && <Button disabled={pending} onClick={() => void refreshConflict()}>读取最新修订并保留输入</Button>}
      {saved && dirty && <details><summary>核对服务器版本</summary><pre>{baseline}</pre></details>}
      {message && <div ref={resultRef}><Alert showIcon type="success" title={message} /></div>}
      {latestURL && <a href={latestURL} onClick={event => onNavigate(event, latestURL)}>查看已发布版本 v{published.snapshot.version}</a>}
    </form>
    {onCancel && sandbox && <details className="trial-details"><summary>沙箱试跑 · 用已有数据验证，不产生告警</summary>{sandbox}</details>}
    <div className="form-actions">
      {onCancel && <Button disabled={pending} onClick={onCancel}>取消</Button>}
      <Button form="rule-form" htmlType="submit" type={canSave ? 'default' : 'primary'} value="validate" disabled={pending}>校验规则</Button>
      {canSave && <Button form="rule-form" htmlType="submit" type={readyToPublish ? 'default' : 'primary'} value="save" disabled={pending || !!conflictID}>保存草稿</Button>}
      {canPublish && !!saved?.draft_revision && <Button form="rule-form" htmlType="submit" type={readyToPublish ? 'primary' : 'default'} value="publish" disabled={pending || !readyToPublish}>
        发布修订 {saved.draft_revision}</Button>}
    </div>
  </section>
    {!onCancel && sandbox}
  </>
}
