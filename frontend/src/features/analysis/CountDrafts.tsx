import { useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../../shared/api/client'
import { errorMessage, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { Pagination, QueryState } from '../../shared/ui/QueryState'

interface Validation {
  rule_id: string
  spec_hash: string
  engine_semantics_version: string
}

interface DraftSummary { rule_id: string; draft_revision: number }
interface Draft extends Validation, DraftSummary { spec: unknown }

export function CountDrafts({ session, initial }: { session: Session; initial: unknown }) {
  const canSave = session.permissions.includes('rules.draft')
  const [selected, setSelected] = useState<Draft>()
  const [offset, setOffset] = useState(0)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const drafts = useAPI<Page<DraftSummary>>(canSave ? '/rules/drafts?offset=' + offset : '', undefined, canSave)

  async function open(id: string) {
    setError(''); setLoading(true)
    try { setSelected(await requestAPI<Draft>('/rules/' + encodeURIComponent(id) + '/draft')) }
    catch (failure) { setError(errorMessage(failure)) }
    finally { setLoading(false) }
  }

  return <section className="panel" aria-labelledby="count-draft-heading"><h2 id="count-draft-heading">{canSave ? 'Count 规则草稿与校验' : '校验 Count 规则'}</h2>
    <p>草稿独立保存。正式分析仍使用固定发布版 R-001 v1。</p>
    {canSave && <>
      <QueryState {...drafts} retry={drafts.reload} />
      <div className="actions">{drafts.data?.items.map(draft =>
        <button type="button" disabled={loading} key={draft.rule_id} onClick={() => void open(draft.rule_id)}>{draft.rule_id} · 草稿 {draft.draft_revision}</button>)}
        {selected && <button type="button" disabled={loading} onClick={() => setSelected(undefined)}>从内置规则复制新草稿</button>}
      </div>
      {drafts.data && drafts.data.items.length > 0 && <Pagination offset={offset} count={drafts.data.items.length} hasMore={drafts.data.has_more} onPage={setOffset} />}
      {error && <p role="alert" className="error-message">{error}</p>}
    </>}
    <DraftForm key={selected ? selected.rule_id + ':' + selected.draft_revision : 'new'} session={session} selected={selected}
      initial={selected?.spec ?? initial} canSave={canSave} onSaved={drafts.reload} />
  </section>
}

function DraftForm({ session, selected, initial, canSave, onSaved }: { session: Session; selected?: Draft; initial: unknown; canSave: boolean; onSaved: () => void }) {
  const [identity, setIdentity] = useState(selected && { id: selected.rule_id, revision: selected.draft_revision })
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [invalid, setInvalid] = useState(false)
  const [conflictID, setConflictID] = useState('')
  const summary = useRef<HTMLParagraphElement>(null)

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const raw = String(new FormData(event.currentTarget).get('spec'))
    const submitter = (event.nativeEvent as SubmitEvent).submitter
    const save = canSave && submitter instanceof HTMLButtonElement && submitter.value === 'save'
    let id = ''
    setError(''); setInvalid(false); setMessage(''); setConflictID(''); setPending(true)
    try {
      const validated = await requestAPI<Validation>('/rules/validate', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: raw }, session.csrf_token)
      id = validated.rule_id
      if (!save) {
        setMessage('规则校验已通过。摘要 ' + validated.spec_hash)
        return
      }
      const revision = identity?.id === id ? identity.revision : 0
      const saved = await requestAPI<Draft>('/rules/' + encodeURIComponent(id) + '/draft', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: '{"draft_revision":' + revision + ',"spec":' + raw + '}',
      }, session.csrf_token)
      setIdentity({ id: saved.rule_id, revision: saved.draft_revision })
      setMessage(saved.rule_id + ' 草稿第 ' + saved.draft_revision + ' 次修订已保存。')
      onSaved()
    } catch (failure) {
      const pointer = failure instanceof ApiError ? failure.details?.[0]?.path : undefined
      setError((pointer ? pointer + ' · ' : '') + errorMessage(failure))
      setInvalid(failure instanceof ApiError && failure.status === 422)
      if (failure instanceof ApiError && failure.status === 409) setConflictID(id)
      window.requestAnimationFrame(() => summary.current?.focus())
    } finally { setPending(false) }
  }

  return <form className="business-form" method="post" action="/api/v1/rules/validate" aria-labelledby="count-draft-heading" onSubmit={submit}>
    <div className="field">
      <label htmlFor="count-json">Count 规则 JSON（必填）</label>
      <textarea id="count-json" name="spec" rows={14} required spellCheck={false} defaultValue={JSON.stringify(initial, null, 2)}
        aria-invalid={invalid || undefined} aria-describedby={invalid ? 'draft-error' : undefined} onInput={() => setInvalid(false)} />
    </div>
    <div className="actions">
      <button type="submit" value="validate" disabled={pending}>{pending ? '正在处理…' : '校验规则'}</button>
      {canSave && <button type="submit" value="save" disabled={pending}>保存草稿</button>}
    </div>
    <p id="draft-error" ref={summary} tabIndex={-1} role="alert" className="error-message">{error}</p>
    {conflictID && <button type="button" onClick={async () => {
      try {
        const current = await requestAPI<Draft>('/rules/' + encodeURIComponent(conflictID) + '/draft')
        setIdentity({ id: current.rule_id, revision: current.draft_revision }); setConflictID(''); setError('')
        setMessage('已读取最新修订号。当前 JSON 已保留，请核对后重新保存。')
      } catch (failure) { setError(errorMessage(failure)) }
    }}>读取最新修订并保留输入</button>}
    {message && <p role="status" className="rule-validation">{message}</p>}
  </form>
}
