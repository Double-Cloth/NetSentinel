import { useState } from 'react'
import { ApiError } from '../../shared/api/client'
import { errorMessage, filterParams, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import { QueryState, Pagination } from '../../shared/ui/QueryState'
import type { Session } from '../../shared/api/session'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'
import { ruleKinds, type DraftSummary, type PublishedRule } from './types'

export function RulesPanel({ session, search, onNavigate, go }: { session: Session; search: string } & DatasetNavigation) {
  const params = new URLSearchParams(search)
  const query = useAPI<PublishedRule[]>('/rules' + (search ? '?' + search : ''))
  const canDraft = session.permissions.includes('rules.draft')
  const [offset, setOffset] = useState(0)
  const drafts = useAPI<Page<DraftSummary>>('/rules/drafts?offset=' + offset, { enabled: canDraft })
  const [pendingID, setPendingID] = useState('')
  const [message, setMessage] = useState('')
  const [error, setError] = useState('')

  async function toggle(rule: PublishedRule) {
    if (pendingID || (rule.enabled && !window.confirm('停用 ' + rule.rule_id + ' 后，新任务将不再使用此规则。确定停用？'))) return
    setPendingID(rule.rule_id); setError(''); setMessage('')
    try {
      const state = await requestAPI<PublishedRule>('/rules/' + rule.rule_id + '/enabled',
        jsonRequest('PATCH', { enabled: !rule.enabled, row_version: rule.row_version }), session.csrf_token)
      setMessage(state.rule_id + (state.enabled ? ' 已启用。' : ' 已停用。'))
      query.reload()
    } catch (failure) {
      const hint = failure instanceof ApiError && failure.status === 409 ? ' 请刷新规则，核对最新状态后重试。' : ''
      setError(errorMessage(failure) + hint)
    } finally { setPendingID('') }
  }

  return <>
    <p className="page-description">新任务使用已启用且来源匹配的发布版本，已排队任务保留原快照。</p>
    <section className="panel" aria-labelledby="published-heading">
      <div className="section-heading"><h2 id="published-heading">已发布规则</h2>
        <button type="button" disabled={query.loading || !!pendingID} onClick={() => { setError(''); query.reload() }}>刷新规则</button>
      </div>
      <search><form key={search} className="filter-form" method="get" action="/rules" aria-label="筛选已发布规则" onSubmit={event => {
        event.preventDefault()
        const next = filterParams(event.currentTarget).toString()
        go('/rules' + (next ? '?' + next : ''))
      }}>
        <div className="field"><label htmlFor="rule-type-filter">类型</label><select id="rule-type-filter" name="type" defaultValue={params.get('type') ?? ''}>
          <option value="">全部类型</option>{Object.entries(ruleKinds).map(([type, name]) => <option value={type} key={type}>{name}</option>)}</select></div>
        <div className="field"><label htmlFor="rule-source-filter">日志来源</label><select id="rule-source-filter" name="source" defaultValue={params.get('source') ?? ''}>
          <option value="">全部来源</option><option value="ssh">SSH</option><option value="nginx">Nginx</option></select></div>
        <div className="field"><label htmlFor="rule-enabled-filter">启用状态</label><select id="rule-enabled-filter" name="enabled" defaultValue={params.get('enabled') ?? ''}>
          <option value="">全部状态</option><option value="true">已启用</option><option value="false">已停用</option></select></div>
        <button type="submit">筛选规则</button><button type="reset" onClick={() => go('/rules')}>清除筛选</button>
      </form></search>
      <QueryState {...query} retry={query.reload} />
      {query.data && (query.data.length ? <div className="table-scroll" role="region" aria-labelledby="published-heading" tabIndex={0}>
        <table className="data-table responsive-table"><thead><tr><th scope="col">规则</th><th scope="col">类型 / 来源</th><th scope="col">最新版本</th><th scope="col">状态</th><th scope="col">操作</th></tr></thead>
          <tbody>{query.data.map(rule => {
            const edit = '/rules/' + rule.rule_id + '/edit'
            const history = '/rules/' + rule.rule_id + '/versions/' + rule.snapshot.version
            return <tr key={rule.rule_id}>
              <th scope="row" data-label="规则">{rule.name}<br /><code>{rule.rule_id}</code></th>
              <td data-label="类型 / 来源">{ruleKinds[rule.type]} / {rule.source.toUpperCase()}</td>
              <td data-label="最新版本"><a href={history} aria-label={rule.rule_id + ' v' + rule.snapshot.version + ' 版本历史'} onClick={event => onNavigate(event, history)}>v{rule.snapshot.version} · 版本历史</a></td>
              <td data-label="状态"><span className="state" data-tone={rule.enabled ? 'success' : undefined}>{rule.enabled ? '已启用' : '已停用'}</span></td>
              <td data-label="操作"><div className="actions">{canDraft && <a href={edit} onClick={event => onNavigate(event, edit)}>编辑草稿</a>}
                {session.permissions.includes('rules.enable') && <button type="button" disabled={!!pendingID} onClick={() => void toggle(rule)}
                  aria-label={(rule.enabled ? '停用 ' : '启用 ') + rule.rule_id}>{rule.enabled ? '停用' : '启用'}</button>}
                {!canDraft && (session.permissions.includes('rules.sandbox') ? <a href={edit} onClick={event => onNavigate(event, edit)}>试跑候选规则</a> : '只读')}</div></td>
            </tr>
          })}</tbody></table></div> : <p>{search ? '没有符合筛选条件的规则。' : '暂无已发布规则。'}</p>)}
      <p role="status">{message}</p>{error && <p className="error-message" role="alert">{error}</p>}
    </section>
    {session.permissions.includes('rules.validate') && <section className="panel" aria-labelledby="drafts-heading">
      <div className="section-heading"><h2 id="drafts-heading">{canDraft ? '规则草稿' : '规则校验与试跑'}</h2></div>
      {!canDraft && <p>可选择已发布规则试跑，或使用页面顶部的「校验并试跑」输入候选规则。草稿保存与发布仅向管理员开放。</p>}
      {canDraft && <><QueryState {...drafts} retry={drafts.reload} />
        {drafts.data && (drafts.data.items.length ? <><ul className="recent-list">{drafts.data.items.map(draft => {
          const edit = '/rules/' + draft.rule_id + '/edit'
          return <li key={draft.rule_id}><a href={edit} onClick={event => onNavigate(event, edit)}>{draft.rule_id} · 草稿修订 {draft.draft_revision}</a></li>
        })}</ul><Pagination offset={offset} count={drafts.data.items.length} hasMore={drafts.data.has_more} pageSize={drafts.data.limit} onPage={setOffset} /></> : <p>暂无已保存的草稿。</p>)}
      </>}
    </section>}
  </>
}
