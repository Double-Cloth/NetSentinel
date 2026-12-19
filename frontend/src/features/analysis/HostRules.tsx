import { Alert, App, Button, Checkbox, Select } from 'antd'
import { useState } from 'react'
import { errorMessage, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { useConfirm } from '../../shared/ui/useConfirm'

interface Host { source_host: string; source: string }
interface Selection extends Host {
  row_version: number
  catalog: string
  rules: { rule_id: string; name: string; version: number; enabled: boolean }[]
}

const hostKey = ({ source_host, source }: Host) => new URLSearchParams({ source_host, source }).toString()
const hostLabel = (host: Host) => host.source_host + ' · ' + host.source.toUpperCase()

export function HostRules({ session, onEditing }: { session: Session; onEditing: (editing: boolean) => void }) {
  const [host, setHost] = useState<Host>()
  const [search, setSearch] = useState('')
  const [offset, setOffset] = useState(0)
  const [draft, setSelection] = useState<{ version: number; catalog: string; ids: string[] }>()
  function setDraft(next: typeof draft) {
    setSelection(next)
    onEditing(!!next)
  }
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const confirm = useConfirm()
  const { message } = App.useApp()
  const editable = session.permissions.includes('rules.hosts')
  const hosts = useAPI<Page<Host>>('/rules/hosts/list?' + new URLSearchParams({ q: search, offset: String(offset), limit: '100' }))
  const path = '/rules/hosts/selection?' + (host ? hostKey(host) : '')
  const selection = useAPI<Selection>(path, { enabled: !!host })
  const current = selection.data
  const ids = draft?.ids ?? current?.rules.filter(rule => rule.enabled).map(rule => rule.rule_id) ?? []
  const changed = !!draft && !!current && (draft.catalog !== current.catalog || draft.version !== current.row_version)

  const canSave = editable && current && current.rules.length > 0 && !changed && (!!draft || current.row_version === 0)

  async function choose(next?: Host) {
    if (host && next && hostKey(next) === hostKey(host)) return
    if (pending || (draft && !await confirm('切换主机会丢失尚未保存的勾选。', '放弃修改并切换'))) return
    setDraft(undefined); setError(''); setHost(next)
  }

  async function save() {
    if (!canSave || !host || !current || pending || selection.error) return
    const disabled = current.rules.filter(rule => rule.enabled && !ids.includes(rule.rule_id))
    if ((disabled.length || !ids.length) && !await confirm(hostLabel(host) + (ids.length
      ? ' 将停用 ' + disabled.length + ' 条规则。已经创建的任务保持不变。'
      : ' 将不再自动分析新日志。仍可手动指定规则复核。'), '保存并停用')) return
    setPending(true); setError('')
    try {
      const result = await requestAPI<Selection>(path, jsonRequest('PUT', {
        row_version: current.row_version, catalog: current.catalog, rule_ids: ids,
      }), session.csrf_token)
      void message.success(hostLabel(result) + ' 已启用 ' + result.rules.filter(rule => rule.enabled).length + ' 条规则')
      setDraft(undefined); selection.reload()
    } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
  }

  return <section className="panel" aria-labelledby="host-rules-heading">
    <div className="section-heading">
      <h2 id="host-rules-heading">主机规则</h2>
      <RefreshButton loading={hosts.loading || selection.loading} disabled={pending}
        onClick={() => { hosts.reload(); selection.reload(); setError('') }}>刷新设置</RefreshButton>
    </div>
    <div className="host-picker">
      <Select aria-label="选择来源主机和日志类型" allowClear disabled={pending} loading={hosts.loading}
        labelInValue value={host ? { value: hostKey(host), label: hostLabel(host) } : null}
        placeholder="选择主机和日志类型" notFoundContent={hosts.loading ? '正在查找主机…' : '没有找到主机'}
        showSearch={{ filterOption: false, onSearch: value => { setOffset(0); setSearch(value) } }}
        onOpenChange={open => { if (!open) { setSearch(''); setOffset(0) } }}
        popupRender={menu => <>{menu}{hosts.data && <div onMouseDown={event => event.preventDefault()}>
          <PageControls page={hosts.data} onPage={setOffset} />
        </div>}</>}
        options={hosts.data?.items.map(item => ({ value: hostKey(item), label: hostLabel(item), host: item }))}
        onChange={(_, option) => void choose(!Array.isArray(option) ? option?.host : undefined)} />
      <span className="muted">{host ? '只影响该主机此类日志的新任务。' : '可搜索已登记的主机和补录过日志的主机。'}</span>
    </div>
    <QueryState {...hosts} retry={hosts.reload} />
    {hosts.data && !hosts.data.items.length && !search && !offset && <p>{editable ? '请先添加日志源主机，或在数据集页面补录日志。' : '暂无可查看的主机规则。'}</p>}
    <QueryState {...selection} retry={selection.reload} />
    {host && <form data-unsaved={!!draft} className="host-options" onSubmit={event => { event.preventDefault(); void save() }}>
      {current && <>
        <p>{current.row_version ? '仅运行已勾选规则的最新版本。' : '目前沿用默认规则。'}{!editable ? '仅管理员可以修改。' : !current.row_version && '保存后只运行勾选的规则，新发布的其他规则需单独勾选。'}</p>
        {!current.rules.length && <p>没有适合这类日志的规则。{editable && '请先发布规则。'}</p>}
        <div className="host-choices">
          {current.rules.map(rule => <Checkbox key={rule.rule_id} checked={ids.includes(rule.rule_id)}
            disabled={!editable || pending || changed || (!ids.includes(rule.rule_id) && ids.length >= 100)}
            onChange={event => {
              const next = event.target.checked ? [...ids, rule.rule_id] : ids.filter(id => id !== rule.rule_id)
              setDraft({ version: current.row_version, catalog: current.catalog, ids: next })
            }}>
            {rule.name} <small>{rule.rule_id} · v{rule.version}</small>
          </Checkbox>)}
        </div>
        {changed && <Alert showIcon type="warning" title="设置已更新，请核对你的勾选。"
          description={'最新启用的规则为 ' + (current.rules.filter(rule => rule.enabled).map(rule => rule.name).join('、') || '无')}
          action={<Button onClick={() => setDraft({ version: current.row_version, catalog: current.catalog, ids: ids.filter(id => current.rules.some(rule => rule.rule_id === id)) })}>保留勾选并核对</Button>} />}
        {error && <Alert type="error" showIcon title={error} />}
        <div className="form-actions">
          <span role="status">已选 {ids.length} / {current.rules.length} 条{!ids.length && '，不自动分析'}</span>
          {editable && <>
            <Button disabled={!draft || pending} onClick={async () => {
              if (await confirm('将恢复到上次读取的主机规则。', '放弃修改')) { setDraft(undefined); setError('') }
            }}>取消修改</Button>
            <Button type="primary" htmlType="submit" loading={pending} disabled={!canSave}>保存主机规则</Button>
          </>}
        </div>
      </>}
    </form>}
  </section>
}
