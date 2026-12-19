import { useState } from 'react'
import { ListHeading } from '../../shared/ui/ListHeading'
import { DraftForm } from './RuleEditor'
import { DetailDialog } from '../../shared/ui/DetailDialog'
import { describeRule } from './explainFinding'
import { decodeExactJSON } from '../../shared/api/client'
import { HostRules } from './HostRules'
import { Empty } from 'antd'
import { FilterForm, sourceField } from '../../shared/ui/FilterPanel'
import { ResourceTable, type RowCommand } from '../../shared/ui/ResourceTable'
import { column } from '../../shared/ui/column'
import { formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import { QueryState, PageControls, RefreshButton } from '../../shared/ui/QueryState'
import type { Session } from '../../shared/api/session'
import { pageURL, withSearch, type Navigation } from '../../shared/ui/navigation'
import { ruleKinds, severityNames, type DraftSummary, type PublishedRule } from './types'

export function RulesPanel({ session, search, onNavigate, go }: { session: Session; search: string } & Navigation) {
  const [editingHost, setEditingHost] = useState(false)
  const params = new URLSearchParams(search)
  const draftParams = new URLSearchParams()
  for (const key of ['offset', 'q']) {
    const value = params.get('draft_' + key)
    if (value) draftParams.set(key, value)
    params.delete('draft_' + key)
  }
  function navigateRules(published: URLSearchParams, draft: URLSearchParams) {
    const next = new URLSearchParams(published)
    draft.forEach((value, name) => next.set('draft_' + name, value))
    go(withSearch('/rules', next))
  }
  const query = useAPI<PublishedRule[]>(withSearch('/rules', params), { retainOnRefresh: true, decode: decodeExactJSON })
  const canDraft = session.permissions.includes('rules.draft')
  const drafts = useAPI<Page<DraftSummary>>(withSearch('/rules/drafts', draftParams), { enabled: canDraft, retainOnRefresh: true })
  const deleted = params.get('deleted') === 'true'
  const commands: RowCommand<PublishedRule>[] = []
  if (deleted && session.permissions.includes('rules.enable')) commands.push({
    label: '恢复规则', removes: true,
    impact: '恢复后，使用默认设置的主机和之前勾选过此规则的主机会重新启用它。',
    run: rule => requestAPI('/rules/' + rule.rule_id + '/enabled',
      jsonRequest('PATCH', { enabled: true, row_version: rule.row_version }), session.csrf_token),
  })
  if (!deleted && session.permissions.includes('rules.delete')) commands.push({
    label: '删除规则', danger: true, removes: true,
    impact: '所有主机都将停用这条规则。只想对某台主机停用时，请在「主机规则」中取消勾选。保留草稿、历史版本及指定版本复核，可从已删除列表恢复。',
    run: rule => requestAPI('/rules/' + rule.rule_id + '/published',
      jsonRequest('DELETE', { row_version: rule.row_version }), session.csrf_token),
  })
  function editor(id: string, label: string) {
    const edit = '/rules/' + id + '/edit'
    return <a href={edit} aria-label={label + ' ' + id} onClick={event => onNavigate(event, edit)}>{label}</a>
  }

  return <>
    <ListHeading title="规则库" action={canDraft ? '新建草稿' : '校验并试跑'} wide>
      {session.permissions.includes('rules.validate') && (close => <DraftForm session={session} go={go}
        onNavigate={onNavigate} onCancel={close} keepOpen={editingHost} onSaved={drafts.reload} />)}
    </ListHeading>
    <p className="page-description">查看已发布版本，按主机选择启用的规则。草稿可先校验和试跑，发布后才会影响新任务。</p>
    <HostRules session={session} onEditing={setEditingHost} />
    <section className="panel" aria-labelledby="published-heading">
      <div className="section-heading"><h2 id="published-heading">已发布规则</h2>
        <RefreshButton loading={query.loading} onClick={query.reload}>刷新规则</RefreshButton>
      </div>
      <FilterForm path="/rules" params={params} go={target => navigateRules(new URLSearchParams(target.split('?')[1]), draftParams)}
        label="筛选规则" fields={[
          { name: 'q', label: '规则名称或 ID' }, { name: 'type', label: '类型', options: ruleKinds }, sourceField,
          { name: 'severity', label: '严重性', options: severityNames },
          { name: 'enabled', label: '默认设置', options: { true: '已启用', false: '已停用' } },
          { name: 'deleted', label: '范围', placeholder: '当前规则', options: { true: '已删除' } },
        ]} />
      <QueryState {...query} retry={query.reload} />
      {query.data && (query.data.length ? <ResourceTable key={params.toString()} label="已发布规则" items={query.data}
          identify={rule => rule.rule_id} describe={rule => rule.name} commands={commands} disabled={!!query.error || query.loading} reload={query.reload}
          actions={rule => {
            const history = '/rules/' + rule.rule_id + '/versions/' + rule.snapshot.version
            return <>
              <a href={history} aria-label={rule.rule_id + ' 版本历史'} onClick={event => onNavigate(event, history)}>版本历史</a>
              {!deleted && (canDraft ? editor(rule.rule_id, '编辑草稿') : session.permissions.includes('rules.sandbox') && editor(rule.rule_id, '试跑'))}
            </>
          }}
          columns={[
            { ...column('规则'), rowScope: 'row',
              render: (_, rule) => <>{rule.name} <small>{rule.rule_id}</small><DetailDialog label="触发条件" title={rule.rule_id + ' · 触发条件'}>{describeRule(rule.snapshot.spec)}</DetailDialog></> },
            { ...column('类型 / 来源'),
              render: (_, rule) => <>{ruleKinds[rule.type]} / {rule.source.toUpperCase()}</> },
            { ...column('最新版本'), render: (_, rule) => 'v' + rule.snapshot.version },
            { ...column('默认设置'), render: (_, rule) => <span className="state" data-tone={rule.enabled ? 'success' : undefined}>
              {deleted ? '已删除' : rule.enabled ? '已启用' : '已停用'}</span> },
          ]} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={params.size ? '没有符合筛选条件的规则。' : '暂无已发布规则。'} />)}
    </section>
    {session.permissions.includes('rules.validate') && <section className="panel" aria-labelledby="drafts-heading">
      <div className="section-heading"><h2 id="drafts-heading">{canDraft ? '规则草稿' : '规则校验与试跑'}</h2>
        {canDraft && <RefreshButton loading={drafts.loading} onClick={drafts.reload}>刷新草稿</RefreshButton>}
      </div>
      {!canDraft && <p>可选择已发布规则试跑，或使用页面顶部的「校验并试跑」输入候选规则。草稿保存与发布仅向管理员开放。</p>}
      {canDraft && <>
        <FilterForm path="/rules" params={draftParams} go={target => navigateRules(params, new URLSearchParams(target.split('?')[1]))}
          label="筛选草稿" fields={[{ name: 'q', label: '规则 ID' }]} />
        <QueryState {...drafts} retry={drafts.reload} />
        {drafts.data && <>
          {drafts.data.items.length ? <ResourceTable key={draftParams.toString()} label="规则草稿" items={drafts.data.items}
            identify={draft => draft.rule_id} reload={drafts.reload} disabled={!!drafts.error || drafts.loading}
            actions={draft => editor(draft.rule_id, '编辑草稿')}
            commands={session.permissions.includes('rules.draft.delete') ? [{
              label: '删除草稿', danger: true, removes: true, impact: '丢弃当前草稿，已发布版本不变。',
              run: draft => requestAPI('/rules/' + draft.rule_id + '/draft',
                jsonRequest('DELETE', { draft_revision: draft.draft_revision }), session.csrf_token),
            }] : []}
            columns={[
              { ...column('规则 ID'), rowScope: 'row', render: (_, draft) => draft.rule_id },
              { ...column('草稿修订'), render: (_, draft) => draft.draft_revision },
              { ...column('更新时间'), render: (_, draft) => formatTime(draft.updated_at_us) },
            ]} /> : <p>暂无符合条件的草稿。</p>}
          <PageControls page={drafts.data} onPage={value => go(pageURL('/rules', new URLSearchParams(search), value, 'draft_offset'))} />
        </>}
      </>}
    </section>}
  </>
}
