import { Alert, Button, Input, Select } from 'antd'
import { useConfirm } from '../../shared/ui/useConfirm'
import { SandboxPanel } from './SandboxPanel'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../../shared/api/client'
import { errorMessage, jsonRequest, requestAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { QueryState } from '../../shared/ui/QueryState'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { decodeRuleJSON, draftTemplate } from './ruleSpec'
import { ruleKinds, type Draft, type PublishedRule, type RuleKind } from './types'

type EditorProps = { session: Session; id?: string } & DatasetNavigation
type Validation = { rule_id: string; spec_hash: string }
type EditableDraft = Draft & { published?: PublishedRule }

async function loadDraft(id: string, signal?: AbortSignal): Promise<EditableDraft> {
  // drafts 是旧版草稿列表路径，同时也是允许使用的规则 ID。
  if (id === 'drafts') {
    const draft = await requestAPI<Draft>('/rules/drafts/draft', { signal }, undefined, decodeRuleJSON)
    if (!draft.row_version) return draft
    const history = await requestAPI<Page<PublishedRule>>('/rules/drafts/versions?limit=1', { signal }, undefined, decodeRuleJSON)
    return { ...draft, published: history.items[0] }
  }
  const detail = await requestAPI<(PublishedRule & { draft?: Draft }) | { draft: Draft }>('/rules/' + id, { signal }, undefined, decodeRuleJSON)
  if ('snapshot' in detail) {
    const draft = detail.draft ?? { rule_id: id, row_version: detail.row_version, draft_revision: 0, spec: detail.snapshot.spec }
    return { ...draft, published: detail }
  }
  return detail.draft
}

export function RuleEditor({ session, id, onNavigate, go }: EditorProps) {
  const [loaded, setLoaded] = useState<EditableDraft>()
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  const allowed = session.permissions.includes('rules.validate')
  useEffect(() => {
    if (!id || !allowed) return
    const controller = new AbortController()
    void (session.permissions.includes('rules.draft') ? loadDraft(id, controller.signal) :
      requestAPI<Page<PublishedRule>>('/rules/' + id + '/versions?limit=1', { signal: controller.signal }, undefined, decodeRuleJSON).then(page => {
        const rule = page.items[0]
        if (!rule) throw new ApiError('规则没有已发布版本。', 404)
        return { rule_id: id, draft_revision: 0, row_version: rule.row_version, spec: rule.snapshot.spec } as EditableDraft
      })).then(
      draft => { if (!controller.signal.aborted) setLoaded(draft) },
      failure => { if (!controller.signal.aborted) setError(errorMessage(failure)) },
    )
    return () => controller.abort()
  }, [id, allowed, retry, session.permissions])
  return <>
    {!allowed ? <p>当前角色仅可访问已发布版本。</p> :
      !id || loaded ? <DraftForm session={session} initial={loaded} go={go} onNavigate={onNavigate} /> :
        <QueryState loading={!error} error={error} retry={() => { setError(''); setRetry(value => value + 1) }} />}
  </>
}

const prettyJSON = (value: unknown) => JSON.stringify(value, null, 2)

function DraftForm({ session, initial, go, onNavigate }: Omit<EditorProps, 'id'> & { initial?: EditableDraft }) {
  const confirm = useConfirm()
  const [saved, setSaved] = useState(initial)
  const [template, setTemplate] = useState<RuleKind>('count')
  const baseline = useMemo(() => prettyJSON(saved?.spec ?? draftTemplate(template)), [saved, template])
  const [raw, setRaw] = useState(baseline)
  const [pending, setPending] = useState(false)
  const [invalid, setInvalid] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [conflictID, setConflictID] = useState('')
  const [published, setPublished] = useState(initial?.published)
  const errorRef = useRef<HTMLParagraphElement>(null)
  const dirty = raw !== baseline
  const canSave = session.permissions.includes('rules.draft')
  const canPublish = session.permissions.includes('rules.publish')
  const publishedRevision = published?.draft_revision === saved?.draft_revision && !!published
  const latestURL = published && '/rules/' + published.rule_id + '/versions/' + published.snapshot.version

  useEffect(() => {
    if (!dirty) return
    const guardUnload = (event: BeforeUnloadEvent) => event.preventDefault()
    // 确认后只重放本次点击，让原链接继续处理历史记录与焦点。
    let approved: HTMLAnchorElement | undefined
    const guardLink = async (event: MouseEvent) => {
      const link = event.target instanceof Element && event.target.closest('a[href]')
      if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || link.getAttribute('href')?.startsWith('#')) return
      if (approved === link || !(link instanceof HTMLAnchorElement)) return
      event.preventDefault()
      event.stopPropagation()
      if (await confirm('草稿有未保存的修改，确定离开？') && link.isConnected) {
        approved = link
        link.click()
        approved = undefined
      }
    }
    window.addEventListener('beforeunload', guardUnload)
    document.addEventListener('click', guardLink, true)
    return () => {
      window.removeEventListener('beforeunload', guardUnload)
      document.removeEventListener('click', guardLink, true)
    }
  }, [dirty, confirm])

  async function act(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const submitter = (event.nativeEvent as SubmitEvent).submitter
    const action = submitter instanceof HTMLButtonElement ? submitter.value : 'validate'
    let id = saved?.rule_id ?? ''
    setError(''); setMessage(''); setInvalid(false); setPending(true)
    try {
      if (action === 'publish') {
        if (!canPublish || !saved?.draft_revision || dirty || conflictID || publishedRevision) return
        if (!await confirm('将 ' + id + ' 的草稿修订 ' + saved.draft_revision + ' 发布为不可变版本，确定继续？')) return
        const result = await requestAPI<PublishedRule>('/rules/' + id + '/publish',
          jsonRequest('POST', { draft_revision: saved.draft_revision, row_version: saved.row_version }), session.csrf_token, decodeRuleJSON)
        setSaved({ ...saved, row_version: result.row_version }); setPublished(result)
        setMessage(id + ' 的修订 ' + saved.draft_revision + ' 已发布为 v' + result.snapshot.version + '。')
        return
      }
      const validated = await requestAPI<Validation>('/rules/validate',
        { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: raw }, session.csrf_token)
      id = validated.rule_id
      if (action !== 'save' || !canSave) {
        setMessage('规则校验通过。摘要 ' + validated.spec_hash)
        return
      }
      if (saved && id !== saved.rule_id) {
        setInvalid(true); setError('/rule_id · 编辑现有草稿时请保留原规则 ID。创建其他规则请使用“新建草稿”。')
        return
      }
      const revision = saved?.draft_revision ?? 0
      const result = await requestAPI<Draft>('/rules/' + id + '/draft', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' },
        body: '{"draft_revision":' + revision + ',"spec":' + raw + '}',
      }, session.csrf_token, decodeRuleJSON)
      if (!initial) { go('/rules/' + id + '/edit'); return }
      setSaved(result); setRaw(prettyJSON(result.spec)); setConflictID('')
      setMessage(id + ' 草稿修订 ' + result.draft_revision + ' 已保存。')
    } catch (failure) {
      const path = failure instanceof ApiError ? failure.details?.[0]?.path : undefined
      setError((path ? path + ' · ' : '') + errorMessage(failure))
      setInvalid(failure instanceof ApiError && failure.status === 422)
      if (failure instanceof ApiError && failure.status === 409) setConflictID(id)
      window.requestAnimationFrame(() => errorRef.current?.focus())
    } finally { setPending(false) }
  }

  async function refreshConflict() {
    setPending(true)
    try {
      const latest = await loadDraft(conflictID)
      setSaved(latest); setConflictID(''); setError(''); setPublished(latest.published)
      setMessage('已读取最新修订，编辑框保留你的输入。请核对服务器草稿后再保存或发布。')
    } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }

  return <><section className="panel" aria-labelledby="draft-heading">
    <h2 id="draft-heading">{saved ? saved.rule_id + (canSave ? ' · 编辑草稿' : ' · 候选规则') : canSave ? '新建规则草稿' : '校验规则 JSON'}</h2>
    <form className="business-form" method="post" action="/api/v1/rules/validate" onSubmit={act}>
      {!saved && <div className="field"><label htmlFor="rule-kind">起始模板</label>
        <Select id="rule-kind" disabled={pending} value={template} onChange={async value => {
          const kind = value as RuleKind
          if (dirty && !await confirm('使用新模板会替换当前 JSON，确定继续？')) return
          setTemplate(kind); setRaw(prettyJSON(draftTemplate(kind))); setInvalid(false); setError(''); setMessage(''); setConflictID('')
        }}
          options={Object.entries(ruleKinds).map(([value, label]) => ({ value, label }))} />
        <small>填写规则 ID 和名称，再按日志来源调整模板。</small>
      </div>}
      {saved && <p>当前草稿修订 {saved.draft_revision || '尚未保存'}。</p>}
      <div className="field">
        <div className="overview-row"><label htmlFor="rule-json">规则 JSON（必填）</label>
          {dirty && <Button disabled={pending} onClick={async () => {
            if (!await confirm('放弃编辑框中的修改并恢复到' + (saved ? '已读取的版本' : '起始模板') + '？')) return
            setRaw(baseline); setInvalid(false); setError(''); setMessage('')
          }}>{saved ? '恢复原稿' : '恢复模板'}</Button>}
        </div>
        <Input.TextArea id="rule-json" name="spec" rows={16} required disabled={pending} spellCheck={false} value={raw}
          aria-invalid={invalid || undefined} aria-describedby={invalid ? 'draft-error' : undefined}
          onChange={event => { setRaw(event.target.value); setInvalid(false); setMessage(''); if (!conflictID) setError('') }} />
      </div>
      <div className="actions">
        <Button htmlType="submit" type={canSave ? 'default' : 'primary'} value="validate" disabled={pending}>校验规则</Button>
        {canSave && <Button htmlType="submit" type="primary" value="save" disabled={pending || !!conflictID}>保存草稿</Button>}
        {canPublish && !!saved?.draft_revision && <Button htmlType="submit" value="publish" disabled={pending || dirty || !!conflictID || publishedRevision}>
          发布修订 {saved.draft_revision}</Button>}
      </div>
      {canPublish && saved && dirty && <span className="muted">先保存修改，再发布对应修订。</span>}
      <p id="draft-error" ref={errorRef} tabIndex={-1} role="alert" className="error-message">{error}</p>
      {conflictID && <Button disabled={pending} onClick={() => void refreshConflict()}>读取最新修订并保留输入</Button>}
      {saved && dirty && <details><summary>核对服务器版本</summary><pre>{baseline}</pre></details>}
      {message && <Alert showIcon type="success" title={message} />}
      {latestURL && <a href={latestURL} onClick={event => onNavigate(event, latestURL)}>查看已发布版本 v{published.snapshot.version}</a>}
    </form>
  </section>
    {session.permissions.includes('rules.sandbox') && <SandboxPanel raw={raw} session={session} onNavigate={onNavigate} />}
  </>
}
