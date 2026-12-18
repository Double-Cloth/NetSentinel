import { FilterForm } from '../../shared/ui/FilterPanel'
import { column } from '../../shared/ui/column'
import { App, Button, Empty, Table } from 'antd'
import { FilterSelect } from '../../shared/ui/FilterSelect'
import { useConfirm } from '../../shared/ui/useConfirm'
import { useState } from 'react'
import { errorMessage, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import { QueryState, PageControls, RefreshButton } from '../../shared/ui/QueryState'
import type { Session } from '../../shared/api/session'
import { pageURL, withSearch, type Navigation } from '../../shared/ui/navigation'
import { ruleKinds, type DraftSummary, type PublishedRule } from './types'

export function RulesPanel({ session, search, onNavigate, go }: { session: Session; search: string } & Navigation) {
  const confirm = useConfirm()
  const params = new URLSearchParams(search)
  const offset = Number(params.get('draft_offset') ?? 0)
  params.delete('draft_offset')
  const query = useAPI<PublishedRule[]>(withSearch('/rules', params))
  const canDraft = session.permissions.includes('rules.draft')
  const drafts = useAPI<Page<DraftSummary>>('/rules/drafts?offset=' + offset, { enabled: canDraft })
  const [pendingID, setPendingID] = useState('')
  const { message } = App.useApp()
  const [error, setError] = useState('')

  async function toggle(rule: PublishedRule) {
    if (pendingID || (rule.enabled && !await confirm('停用 ' + rule.rule_id + ' 后，新任务将不再使用此规则。已排队的快照不受影响。', '停用规则'))) return
    setPendingID(rule.rule_id); setError('')
    try {
      const state = await requestAPI<PublishedRule>('/rules/' + rule.rule_id + '/enabled',
        jsonRequest('PATCH', { enabled: !rule.enabled, row_version: rule.row_version }), session.csrf_token)
      void message.success(state.rule_id + (state.enabled ? ' 已启用。' : ' 已停用。'))
      query.reload()
    } catch (failure) {
      setError(errorMessage(failure))
    } finally { setPendingID('') }
  }

  return <>
    <p className="page-description">新任务使用已启用且来源匹配的发布版本，已排队任务保留原快照。</p>
    <section className="panel" aria-labelledby="published-heading">
      <div className="section-heading"><h2 id="published-heading">已发布规则</h2>
        <RefreshButton loading={query.loading} disabled={!!pendingID} onClick={() => { setError(''); query.reload() }}>刷新规则</RefreshButton>
      </div>
      <FilterForm path="/rules" params={params} go={go} label="筛选已发布规则" button="筛选规则">
      <div className="field"><label htmlFor="rule-type-filter">类型</label><FilterSelect id="rule-type-filter" name="type" defaultValue={params.get('type') ?? ''}
          options={[{ value: '', label: '全部类型' }, ...Object.entries(ruleKinds).map(([value, label]) => ({ value, label }))]} /></div>
        <div className="field"><label htmlFor="rule-source-filter">日志来源</label><FilterSelect id="rule-source-filter" name="source" defaultValue={params.get('source') ?? ''}
          options={[{ value: '', label: '全部来源' }, { value: 'ssh', label: 'SSH' }, { value: 'nginx', label: 'Nginx' }]} /></div>
        <div className="field"><label htmlFor="rule-enabled-filter">启用状态</label><FilterSelect id="rule-enabled-filter" name="enabled" defaultValue={params.get('enabled') ?? ''}
          options={[{ value: '', label: '全部状态' }, { value: 'true', label: '已启用' }, { value: 'false', label: '已停用' }]} /></div>
    </FilterForm>
      <QueryState {...query} retry={query.reload} />
      {query.data && (query.data.length ? <div className="table-scroll" role="region" aria-labelledby="published-heading" tabIndex={0}>
        <Table className="data-table responsive-table" pagination={false} rowKey="rule_id" dataSource={query.data}
          columns={[
            { ...column('规则'), rowScope: 'row',
              render: (_, rule) => <>{rule.name}<br /><code>{rule.rule_id}</code></> },
            { ...column('类型 / 来源'),
              render: (_, rule) => <>{ruleKinds[rule.type]} / {rule.source.toUpperCase()}</> },
            { ...column('最新版本'),
              render: (_, rule) => {
                const history = '/rules/' + rule.rule_id + '/versions/' + rule.snapshot.version
                return <a href={history} aria-label={rule.rule_id + ' v' + rule.snapshot.version + ' 版本历史'} onClick={event => onNavigate(event, history)}>v{rule.snapshot.version} · 版本历史</a>
              } },
            { ...column('状态'),
              render: (_, rule) => <span className="state" data-tone={rule.enabled ? 'success' : undefined}>{rule.enabled ? '已启用' : '已停用'}</span> },
            { ...column('操作'),
              render: (_, rule) => {
                const edit = '/rules/' + rule.rule_id + '/edit'
                return <><div className="row-actions">{canDraft && <a href={edit} onClick={event => onNavigate(event, edit)}>编辑草稿</a>}
                  {session.permissions.includes('rules.enable') && <Button type="link" danger={rule.enabled} loading={pendingID === rule.rule_id} disabled={!!pendingID} onClick={() => void toggle(rule)}
                    aria-label={(rule.enabled ? '停用 ' : '启用 ') + rule.rule_id}>{rule.enabled ? '停用' : '启用'}</Button>}
                  {!canDraft && (session.permissions.includes('rules.sandbox') ? <a href={edit} onClick={event => onNavigate(event, edit)}>试跑候选规则</a> : '只读')}</div></>
              } },
          ]} /></div> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={params.size ? '没有符合筛选条件的规则。' : '暂无已发布规则。'} />)}
      {error && <p className="error-message" role="alert">{error}</p>}
    </section>
    {session.permissions.includes('rules.validate') && <section className="panel" aria-labelledby="drafts-heading">
      <div className="section-heading"><h2 id="drafts-heading">{canDraft ? '规则草稿' : '规则校验与试跑'}</h2></div>
      {!canDraft && <p>可选择已发布规则试跑，或使用页面顶部的「校验并试跑」输入候选规则。草稿保存与发布仅向管理员开放。</p>}
      {canDraft && <><QueryState {...drafts} retry={drafts.reload} />
        {drafts.data && (drafts.data.items.length || offset ? <><ul className="recent-list">{drafts.data.items.map(draft => {
          const edit = '/rules/' + draft.rule_id + '/edit'
          return <li key={draft.rule_id}><a href={edit} onClick={event => onNavigate(event, edit)}>{draft.rule_id} · 草稿修订 {draft.draft_revision}</a></li>
        })}</ul><PageControls page={drafts.data} onPage={value => go(pageURL('/rules', params, value, 'draft_offset'))} /></> : <p>暂无已保存的草稿。</p>)}
      </>}
    </section>}
  </>
}
