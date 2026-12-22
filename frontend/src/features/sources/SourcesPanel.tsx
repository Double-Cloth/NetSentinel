import { asConnection, ConnectionFields, connectionDraft, normalizeAccess, type Access } from './ConnectionFields'
import { connectionChanged, entryConnection, manifestTemplate, readManifest } from './sourceManifest'
import { SourceJSON } from './SourceJSON'
import { SourceOnboarding } from './SourceOnboarding'
import { diagnostic } from '../../shared/api/diagnostics'
import { ResourceTable, type RowCommand } from '../../shared/ui/ResourceTable'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { useConfirm } from '../../shared/ui/useConfirm'
import { column } from '../../shared/ui/column'
import { Alert, Button, Checkbox, Empty, Input, Radio, Select } from 'antd'
import { Icon } from '../../shared/ui/Icon'
import { useMemo, useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../../shared/api/client'
import { AuthorizationReadiness } from './AuthorizationReadiness'
import { errorMessage, formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { ListHeading } from '../../shared/ui/ListHeading'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { classifications, formats } from '../datasets/types'
import { SourceHealth, refreshSources, sourceHealth, sourcePath, utcTime, type Source, type SourceInput } from './source'
import { ConnectionSummary } from './ConnectionSummary'

interface Attempt {
  id: string
  kind: 'scheduled' | 'retry' | 'test'
  status: 'queued' | 'running' | 'succeeded' | 'failed'
  created_at_us: number
  batch_id: string | null
  consumed_bytes: number
  valid_lines: number
  ignored_lines: number
  error_lines: number
  error: Source['last_error']
  preview?: { line_no: number; status: keyof typeof classifications; code?: string }[]
}

interface Option { source_ref: string; label: string }

const attemptLabels = { queued: '排队中', running: '读取与处理', succeeded: '已完成', failed: '失败' }
const attemptKinds = { scheduled: '定时采集', retry: '手动重试', test: '连接测试' }

function pendingAttempt(attempt: Attempt) { return attempt.status === 'queued' || attempt.status === 'running' }
function pendingAttempts(page: Page<Attempt>) { return page.items.some(pendingAttempt) }

function SourcesTable({ query, onNavigate, session, onPage }: Pick<Navigation, 'onNavigate'> & {
  query: ReturnType<typeof useAPI<Page<Source>>>
  session: Session; onPage: (offset: number) => void
}) {
  const { data, error, reload } = query
  const managed = session.permissions.includes('sources.manage')
  const commands: RowCommand<Source>[] = []
  if (session.permissions.includes('sources.retry')) commands.push({
    label: '重试采集', impact: '将排队读取新日志，可能触发告警与通知。', available: source => source.enabled,
    run: (source, key) => requestAPI('/log-sources/' + source.id + '/retry',
      jsonRequest('POST', { row_version: source.row_version }, key), session.csrf_token),
  })
  if (session.permissions.includes('sources.delete')) commands.push({
    label: '删除主机', danger: true, removes: true, impact: '停止采集并释放授权，保留历史批次和告警。重新添加会从头读取，可能产生重复告警。',
    run: source => requestAPI('/log-sources/' + source.id, jsonRequest('DELETE', { row_version: source.row_version }), session.csrf_token),
  })
  return <>
    <QueryState {...query} />
    {data && (data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的日志源。" /> :
      <ResourceTable label="日志源状态表" items={data.items} identify={source => source.id} describe={source => source.name}
        reload={reload} disabled={!!error}
        onPageEmptied={data.offset && !data.has_more ? () => onPage(Math.max(0, data.offset - data.limit)) : undefined}
        actions={source => {
          const url = sourcePath + '/' + source.id
          return <a href={url} onClick={event => onNavigate(event, url)}>{managed ? '查看与编辑' : '查看详情'}</a>
        }}
        commands={commands}
        columns={[
          { ...column('日志源'), rowScope: 'row',
            render: (_, source) => {
              const url = sourcePath + '/' + source.id
              return <a href={url} onClick={event => onNavigate(event, url)}>{source.name}</a>
            } },
          { ...column('状态'),
            render: (_, source) => <><SourceHealth health={source.health} />
            {source.enabled && source.last_error && <><br />{source.last_error.message}</>}</> },
          { ...column('最近成功'),
            render: (_, source) => utcTime(source.last_success_at_us) },
          { ...column('下次采集'),
            render: (_, source) => utcTime(source.next_collection_at_us) },
        ]} />)}
    {data && <PageControls page={data} onPage={onPage} />}
  </>
}

export function SourcesPanel({ session, onNavigate, go, search }: Navigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  const query = useAPI<Page<Source>>('/log-sources?' + params, { pollWhen: refreshSources })
  return <>
    <ListHeading title="源主机" action="添加主机" wide>
      {session.permissions.includes('sources.manage') && (close => <SourceForm session={session} onCancel={close}
        onSaved={source => go(sourcePath + '/' + source.id)} />)}
    </ListHeading>
    <p className="page-description">检查采集计划与最近成功时间。进入日志源可查看执行记录、积压与失败原因。</p>
    <section className="panel" aria-labelledby="sources-heading">
      <div className="section-heading"><h2 id="sources-heading" tabIndex={-1}>主机列表</h2>
        <RefreshButton loading={query.loading} onClick={query.reload}>刷新状态</RefreshButton>
      </div>
      <FilterForm path={sourcePath} params={params} go={go} label="筛选主机" fields={[
        { name: 'q', label: '主机名或 ID' }, { name: 'format', label: '日志格式', options: formats },
        { name: 'health', label: '采集状态', options: sourceHealth },
        { name: 'order', label: '排序', placeholder: '按名称', options: { attention: '异常优先' } },
      ]} />
      <SourcesTable key={search} query={query} session={session} onNavigate={onNavigate} onPage={value => go(pageURL(sourcePath, params, value))} />
    </section>
    {session.permissions.includes('sources.manage') ? null : <p className="muted">当前为只读访问，只有管理员可配置、测试或重试日志源。</p>}
  </>
}

export function SourceDetail({ session, id, search, onNavigate, go }: Navigation & { session: Session; id: string; search: string }) {
  const params = new URLSearchParams(search)
  const offset = Number(params.get('offset') ?? 0)
  const selected = params.get('attempt')
  params.delete('attempt')
  const apiPath = '/log-sources/' + encodeURIComponent(id)
  const url = sourcePath + '/' + id
  const query = useAPI<Source>(apiPath, { pollWhen: source => source.health !== 'deleted' })
  const deleted = query.data?.health === 'deleted'
  const managed = session.permissions.includes('sources.manage') && !deleted
  const attempts = useAPI<Page<Attempt>>(apiPath + '/attempts?' + params, { pollWhen: !deleted && offset === 0 ? refreshSources : pendingAttempts })
  const [editingVersion, setEditingVersion] = useState<number>()
  const editing = editingVersion !== undefined
  const [reset, setReset] = useState(0)
  const [pending, setPending] = useState('')
  const [error, setError] = useState('')
  const request = useRef<{ signature: string; key: string }>(null)
  const summary = useRef<HTMLParagraphElement>(null)

  async function submit(action: 'test' | 'retry', source: Source) {
    setError(''); setPending(action)
    const signature = action + ':' + source.row_version
    const key = request.current?.signature === signature ? request.current.key : crypto.randomUUID()
    request.current = { signature, key }
    try {
      const response = await requestAPI<{ attempt_id: string }>(apiPath + '/' + action, jsonRequest('POST', { row_version: source.row_version }, key), session.csrf_token)
      request.current = null
      go(url + '?attempt=' + encodeURIComponent(response.attempt_id))
      window.requestAnimationFrame(() => document.getElementById('attempt-heading')?.focus())
      if (!offset) attempts.reload()
      query.reload()
    } catch (failure) {
      setError(errorMessage(failure)); window.requestAnimationFrame(() => summary.current?.focus())
      if (failure instanceof ApiError && failure.status >= 400 && failure.status < 500) request.current = null
    } finally { setPending('') }
  }

  return <>
    <QueryState {...query} />
    <div className="source-workspace">
      {query.data && <section className="panel" aria-labelledby="source-heading">
        <div className="section-heading">
          <div className="source-identity">
            <h2 id="source-heading"><Icon name="server" size={20} />{query.data.name}</h2>
            <SourceHealth health={query.data.health} />
          </div>
          <div className="actions">
            <RefreshButton loading={query.loading || attempts.loading} onClick={() => { query.reload(); attempts.reload() }}>刷新状态</RefreshButton>
            {managed && <>
              {session.permissions.includes('sources.test') && <Button type={!query.data.enabled && query.data.health !== 'pending' ? 'primary' : 'default'} disabled={editing || !!pending || !!query.error || query.data.health === 'pending'} onClick={() => query.data && void submit('test', query.data)}>{pending === 'test' ? '正在提交…' : '测试连接与预览'}</Button>}
              {session.permissions.includes('sources.retry') && <Button type={query.data.health === 'failed' ? 'primary' : 'default'} disabled={editing || !!pending || !!query.error || !query.data.enabled} onClick={() => query.data && void submit('retry', query.data)}>{pending === 'retry' ? '正在提交…' : '重试采集'}</Button>}
            </>}
          </div>
        </div>
        {query.data.health === 'pending' && managed && <p className="stage-note">请先配置 SFTP 连接或绑定授权条目，再测试连接。</p>}
        {query.data.last_error && <p className="error-message">{query.data.last_error.message}</p>}
        <dl className="source-summary">
          <div><dt>日志格式</dt><dd>{formats[query.data.format]}</dd></div>
          {!deleted && <div><dt>采集间隔</dt><dd>{query.data.interval_seconds} 秒</dd></div>}
          <div><dt>最近成功</dt><dd>{utcTime(query.data.last_success_at_us)}</dd></div>
          {!deleted && <div><dt>下次采集</dt><dd>{utcTime(query.data.next_collection_at_us)}</dd></div>}
          <div><dt>已读取</dt><dd>{query.data.next_offset.toLocaleString()} 字节</dd></div>
          {!deleted && <div><dt>下次读取</dt><dd>第 {query.data.next_line.toLocaleString()} 行</dd></div>}
        </dl>
        {managed && <SourceOnboarding source={query.data} />}
        <div className="source-links">
          <a href={'/datasets?log_source_id=' + id} onClick={event => onNavigate(event, '/datasets?log_source_id=' + id)}>查看此来源的采集批次<Icon name="right" size={14} /></a>
          {query.data.generation && <details><summary>采集文件标识</summary><code>{query.data.generation}</code></details>}
          {!managed && <span className="muted">{deleted ? '主机已删除，仅保留历史记录。' : '当前为只读访问。'}</span>}
          {managed && editing && <small>保存修改后可测试连接或重试采集。</small>}
        </div>
        <p ref={summary} tabIndex={-1} role="alert" className="error-message">{error}</p>
      </section>}
      {managed && query.data && <section className="panel" aria-labelledby="edit-source-heading">
        <ConnectionSummary connection={query.data.connection} />
        <details className="source-editor">
        <summary><strong id="edit-source-heading">编辑采集设置</strong></summary>
        <SourceForm key={id + ':' + reset + ':' + (editingVersion ?? query.data.row_version)} session={session} stale={!!query.error} source={query.data}
          onEditing={dirty => setEditingVersion(previous => dirty ? previous ?? query.data?.row_version : undefined)}
          onReset={() => { setEditingVersion(undefined); setReset(reset + 1) }} onSaved={updated => {
            if (updated.id !== id) go(sourcePath + '/' + updated.id)
            else { query.reload(); attempts.reload() }
          }} />
        </details>
      </section>}
    </div>
    {selected && <AttemptDetail key={selected} path={apiPath + '/attempts/' + encodeURIComponent(selected)} onNavigate={onNavigate} />}
    <section className="panel" aria-labelledby="attempts-heading">
      <h2 id="attempts-heading">采集与测试记录</h2>
      <FilterForm path={url} params={params} go={go} label="筛选记录" time fields={[
        { name: 'kind', label: '类型', options: attemptKinds }, { name: 'status', label: '结果', options: attemptLabels },
      ]} />
      <QueryState {...attempts} />
      {attempts.data && <>
        {attempts.data.items.length ? <ResourceTable key={params.toString()} label="采集与测试记录表" items={attempts.data.items} identify={item => item.id}
            actions={item => {
              const next = new URLSearchParams(params)
              next.set('attempt', item.id)
              const target = url + '?' + next
              return <a href={target} onClick={event => onNavigate(event, target)}>查看记录</a>
            }}
            columns={[
              { ...column('类型 / 创建时间'), rowScope: 'row',
                render: (_, item) => <>{attemptKinds[item.kind]}<br />{formatTime(item.created_at_us)}</> },
              { ...column('结果'),
                render: (_, item) => <>{attemptLabels[item.status]}{item.error && <><br />{item.error.message}</>}</> },
            ]} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无采集或测试记录。" />}
        <PageControls page={attempts.data} onPage={value => go(pageURL(url, params, value))} />
      </>}
    </section>
  </>
}

function AttemptDetail({ path, onNavigate }: { path: string; onNavigate: Navigation['onNavigate'] }) {
  const query = useAPI<Attempt>(path, { pollWhen: pendingAttempt })
  const item = query.data
  return <section className="panel" aria-labelledby="attempt-heading">
    <h2 id="attempt-heading" tabIndex={-1}>执行详情</h2><QueryState {...query} />
    {item && <>
      <p role="status">{attemptKinds[item.kind]} · {attemptLabels[item.status]}</p>
      {item.error && <p className="error-message">{item.error.message}</p>}
      {item.status === 'succeeded' && item.kind !== 'test' && <p>本次读取 {item.consumed_bytes} 字节 · 有效 {item.valid_lines} / 异常 {item.error_lines} / 忽略 {item.ignored_lines} 行</p>}
      {item.batch_id && <a href={'/datasets/' + item.batch_id} onClick={event => onNavigate(event, '/datasets/' + item.batch_id)}>查看不可变批次</a>}
      {!!item.preview?.length && <details open><summary>采样诊断（最多 100 行）</summary>
        <ol>{item.preview.map(line => <li key={line.line_no}>第 {line.line_no} 行 · {classifications[line.status]} {line.code && diagnostic(line.code)}</li>)}</ol>
      </details>}
      {item.kind === 'test' && item.status === 'succeeded' && <p>连接已通过。测试不会推进断点或生成批次。请核对诊断后在采集设置中启用定时采集。</p>}
    </>}
  </section>
}

function SourceForm({ session, source, onSaved, stale, onEditing, onReset, onCancel }: {
  session: Session; stale?: boolean; source?: Source; onSaved: (source: Source) => void
  onEditing?: (dirty: boolean) => void; onReset?: () => void; onCancel?: () => void
}) {
  const confirm = useConfirm()
  const [dirty, markDirty] = useState(false)
  function setDirty(value: boolean) {
    markDirty(value)
    onEditing?.(value)
    if (value) { setInvalid(''); setNotice(''); setError('') }
  }
  const canBind = !source || source.health === 'pending'
  const options = useAPI<Option[]>('/log-sources/options', { enabled: canBind })
  const access = useAPI<Access>('/log-sources/connection-options')
  const authorized = normalizeAccess(access.data)
  const [method, setMethod] = useState<'direct' | 'json' | 'manifest' | 'later'>()
  const [ref, setRef] = useState('')
  const [raw, setRaw] = useState<string>()
  const [entryRef, setEntryRef] = useState('')
  const manifest = useMemo(() => raw === undefined ? { entries: [], error: '' } : readManifest(raw), [raw])
  const selected = manifest.entries.length === 1 ? manifest.entries[0] : manifest.entries.find(item => item.ref === entryRef)
  const [draft, setDraft] = useState<ReturnType<typeof connectionDraft>>()
  const [saved, setSaved] = useState(source?.connection)
  const original = saved ?? source?.connection
  const available = authorized.targets.length > 0
  const mode = method ?? (original || (available && canBind) ? 'direct' : 'manifest')
  const direct = mode === 'direct'
  const json = mode === 'json'
  const connection = draft ?? connectionDraft(original, authorized.targets)
  const selectedRef = canBind && mode === 'manifest' && options.data?.some(item => item.source_ref === ref) ? ref : ''
  const incomplete = canBind && mode === 'manifest' && (!selectedRef || options.loading || !!options.error)
  const edited = json && selected ? entryConnection(selected) : asConnection(connection)
  const sendConnection = (direct || json) && connectionChanged(edited, original)
  const [format, setFormat] = useState(source?.format ?? 'ssh_rfc3339')
  const [year, setYear] = useState(source?.year?.toString() ?? '')
  const [timezone, setTimezone] = useState(source?.timezone ?? '')
  const [enabled, setEnabled] = useState(source?.enabled ?? false)
  const [version, setVersion] = useState(source?.row_version)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [invalid, setInvalid] = useState('')
  const [conflict, setConflict] = useState(false)
  const [notice, setNotice] = useState('')
  const summary = useRef<HTMLParagraphElement>(null)
  const request = useRef<{ signature: string; key: string }>(null)
  const title = source ? 'edit-source-heading' : 'create-source-heading'
  const changed = dirty && source && version !== source.row_version
  const missingKeys = sendConnection && (!authorized.host_keys.length || !authorized.client_keys.length)
  const disabled = pending || stale || changed || conflict || incomplete || missingKeys || (sendConnection && !available) ||
    (json && (!selected || !!manifest.error))

  async function switchMethod(next: typeof mode) {
    if (next === 'json' && raw === undefined) {
      const name = document.querySelector<HTMLInputElement>('#source-name')?.value.trim() ?? ''
      setRaw(manifestTemplate(asConnection(connection), name))
    }
    if (next === 'direct' && raw !== undefined) {
      if (!selected) {
        if (!await confirm('清单格式不完整或尚未选择条目。切回表单会丢弃这份 JSON。', '放弃 JSON')) return
        setRaw(undefined)
      } else {
        setDraft(connectionDraft(selected))
      }
    }
    setMethod(next)
    setError(''); setInvalid('')
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (disabled) return
    const data = new FormData(event.currentTarget)
    const input: SourceInput = { name: String(data.get('name')).trim(), format, interval_seconds: Number(data.get('interval_seconds')),
      enabled: mode !== 'later' && enabled, ...(format === 'ssh_rfc3164' && { year: Number(year), timezone: timezone.trim() }) }
    if (direct && sendConnection && (!connection.host_key_file || !connection.private_key_file)) {
      const missing = !connection.host_key_file ? 'host_key_file' : 'private_key_file'
      setInvalid('/connection/' + missing)
      document.getElementById(missing)?.focus()
      return
    }
    if (selectedRef && !await confirm('将使用部署者提供的连接参数，请核对所选主机。', '绑定授权条目', false)) return
    if (input.enabled !== !!source?.enabled && !await confirm(input.enabled
      ? '将按计划拉取日志，匹配的规则可能创建告警并触发通知。'
      : '将停止后续定时采集，保留已有批次和告警。', input.enabled ? '启用采集' : '停用采集', !input.enabled)) return
    const payload = { ...input, ...(source && { row_version: version }), ...(selectedRef && { source_ref: selectedRef }),
      ...(sendConnection && { connection: edited }) }
    const signature = JSON.stringify(payload)
    const key = request.current?.signature === signature ? request.current.key : crypto.randomUUID()
    request.current = { signature, key }
    setPending(true); setError(''); setNotice(''); setInvalid(''); setConflict(false)
    try {
      const save = (replace = false) => requestAPI<Source>('/log-sources' + (source ? '/' + source.id : ''),
        jsonRequest(source ? 'PATCH' : 'POST', replace ? { ...payload, enabled: false, replace_source: true } : payload, source ? undefined : key), session.csrf_token)
      let updated: Source
      try {
        updated = await save()
      } catch (failure) {
        if (!(failure instanceof ApiError && failure.code === 'SOURCE_REPLACE_REQUIRED')) throw failure
        if (!await confirm('地址、账号或文件路径已改变。原主机将停用并移出列表，历史和断点仍保留。新主机会保持停用，启用后从头读取，可能重复告警。', '更换采集目标')) return
        updated = await save(true)
      }
      if (payload.connection) setSaved(payload.connection)
      setDraft(undefined)
      if (!json) { setRaw(undefined); setEntryRef(''); setMethod(undefined) }
      request.current = null
      setDirty(false); setVersion(updated.row_version)
      setNotice(updated.health === 'pending' ? '主机已保存。请配置 SFTP 连接或绑定授权条目。' : updated.enabled ? '采集计划已保存，请在采集记录中核对结果。' : '已保存。建议测试连接后启用采集。')
      onSaved(updated)
    } catch (failure) {
      setError(errorMessage(failure))
      if (failure instanceof ApiError) {
        setInvalid(failure.details?.[0]?.path ?? '')
        if (failure.code === 'SOURCE_ALREADY_BOUND' && selectedRef) {
          setRef(''); options.reload()
        } else setConflict(!!source && failure.code === 'VERSION_CONFLICT')
        if (failure.status >= 400 && failure.status < 500) request.current = null
      }
      window.requestAnimationFrame(() => {
        const field = summary.current?.closest('form')?.querySelector<HTMLElement>('[aria-invalid="true"]')
        const target = field ?? summary.current
        target?.focus()
      })
    } finally { setPending(false) }
  }

  function field(path: string) {
    return invalid === path ? { 'aria-invalid': true, 'aria-describedby': title + '-error' } : {}
  }

  return <form data-unsaved={dirty} onChange={event => {
    if (event.target instanceof HTMLInputElement && !['radio', 'file'].includes(event.target.type)) setDirty(true)
  }} inert={pending} aria-busy={pending}
    className="business-form source-form" method="post" action="/api/v1/log-sources"
    aria-labelledby={source ? title : undefined} aria-label={source ? undefined : '添加主机'} onSubmit={submit}>
    {(canBind || original || available) && <div className="field">
      <Radio.Group className="setup-modes" aria-label="连接方式" value={mode} optionType="button"
        onChange={event => void switchMethod(event.target.value)}>
        <Radio.Button value="direct">手动配置 SFTP</Radio.Button>
        <Radio.Button value="json">编辑 sources.json</Radio.Button>
        {(canBind || !original) && <Radio.Button value="manifest">{canBind ? '绑定授权条目' : '沿用原连接'}</Radio.Button>}
        {canBind && <Radio.Button value="later">稍后配置</Radio.Button>}
      </Radio.Group>
      <small>{direct ? '在面板填写连接参数，保存到本机数据库。密钥只从服务器的授权目录选择。'
        : json ? '保存主机只将当前连接写入数据库。下载清单可保留完整文件，服务器上的只读清单不会改动。'
        : mode === 'manifest' ? '沿用服务器已加载的连接参数，无需填写密钥和路径。'
          : '只登记主机与采集计划。以后在详情页补齐连接，才能测试或启用采集。'}</small>
    </div>}
    <QueryState {...access} />
    {(direct || json) && access.data && !available && <Alert showIcon type="warning" title="尚未开放手动配置"
      description="保存连接前请挂载只读密钥目录并设置 NETSENTINEL_SOURCE_TARGETS，再重启 API。仍可编辑和下载清单，或绑定授权条目。" />}
    <div className="source-fields">
      {json && <SourceJSON raw={raw ?? ''} entries={manifest.entries} selected={selected} access={access.data}
        error={manifest.error} invalid={invalid}
        onChange={(text, replace) => { setRaw(text); if (replace) setEntryRef(''); setDirty(true) }}
        onSelect={value => { setEntryRef(value); setDirty(true) }} />}
      <div className="source-plan">
        <h3><Icon name="clock" />采集计划</h3>
        {canBind && mode === 'manifest' && <div className="field full">
          <div className="field-heading">
            <label htmlFor="source-ref">授权条目</label>
            <RefreshButton loading={options.loading} onClick={options.reload}>刷新授权条目</RefreshButton>
          </div>
          <Select id="source-ref" value={selectedRef || undefined} aria-required placeholder="选择未绑定的主机"
            loading={options.loading} disabled={!options.data?.length} {...field('/source_ref')}
            options={options.data?.map(item => ({ value: item.source_ref, label: item.label }))}
            onChange={value => { setMethod('manifest'); setRef(value); setDirty(true) }} />
          <QueryState {...options} />
          <small>{options.data?.length === 0 ? '暂无未绑定条目。请核对 sources.json 挂载，更新后需重启 API。'
            : '每个条目只能绑定一次。保存前请核对主机和日志格式。'}</small>
        </div>}
        <div className="field full"><label htmlFor="source-name">来源主机名</label>
          <Input id="source-name" name="name" required maxLength={128} defaultValue={source?.name} spellCheck={false} {...field('/name')} />
          <small>{format.startsWith('ssh') ? '请填写 SSH 日志中记录的主机名。' : '请使用固定的 Nginx 来源标识。'}</small></div>
        <div className="field"><label htmlFor="source-format">解析格式</label>
          <Select id="source-format" value={format} onChange={value => { setDirty(true); setFormat(value) }} {...field('/format')}
            options={Object.entries(formats).map(([value, label]) => ({ value, label }))} />
          <small>{{ ssh_rfc3339: 'SSH 时间含日期和时区。', ssh_rfc3164: '传统系统日志，需补年份和时区。',
            nginx_combined: 'Nginx 默认组合访问日志。', nginx_json_v1: '每行一条 v1 格式的访问记录。' }[format]}</small></div>
        {format === 'ssh_rfc3164' && <>
          <div className="field"><label htmlFor="source-year">日志年份</label><Input id="source-year" name="year" type="number" min={1} max={9999} value={year} onChange={event => setYear(event.target.value)} required {...field('/year')} /><small>用于补全每行缺失的年份。</small></div>
          <div className="field"><label htmlFor="source-timezone">日志时区</label><Input id="source-timezone" name="timezone" value={timezone} onChange={event => setTimezone(event.target.value)} required {...field('/timezone')} /><small>按日志所在时区换算 UTC，如 Asia/Shanghai。</small></div>
        </>}
        <div className="field"><label htmlFor="source-interval">采集间隔（秒）</label>
          <Input title="30 至 3600 秒" id="source-interval" name="interval_seconds" type="number" min={30} max={3600} required defaultValue={source?.interval_seconds ?? 60} {...field('/interval_seconds')} /><small>检查新日志的间隔，30–3600 秒。</small></div>
        <div className="field full">
          <Checkbox disabled={mode === 'later'} id="source-enabled" name="enabled" onChange={event => setEnabled(event.target.checked)}
            aria-describedby={source?.generation ? undefined : 'source-first-read'} checked={mode !== 'later' && enabled}>启用定时采集</Checkbox>
          {source?.generation && <small>按间隔自动读取新日志，停用后保留断点。</small>}
          {!source?.generation && <small id="source-first-read">启用后按间隔拉取。首次采集从头读取，历史记录也可能触发告警。</small>}
        </div>
      </div>
      {direct && available && access.data && <ConnectionFields draft={connection} access={access.data} invalid={invalid}
        onChange={next => {
          setDraft(next); setDirty(true)
          if (selected) setRaw(JSON.stringify(manifest.entries.map(item => item === selected ? { ...item, ...asConnection(next) } : item), null, 2))
        }} />}
    </div>
    <p id={title + '-error'} ref={summary} tabIndex={-1} role="alert" className="error-message">{error}</p>
    <AuthorizationReadiness access={authorized} loading={access.loading} onRefresh={access.reload} />
    {changed && <Alert type="warning" showIcon title="采集设置已更新，请核对最新版本。当前输入已保留。" />}
    {(conflict || changed) && source && <Button disabled={pending} onClick={async () => {
      setPending(true)
      try {
        const current = await requestAPI<Source>('/log-sources/' + source.id)
        setVersion(current.row_version); setSaved(current.connection); setConflict(false); setError(''); setNotice('已读取最新版本，原输入已保留。核对后可再次保存。')
      } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
    }}>读取最新版本并保留输入</Button>}
    {stale && <p className="muted">请先重新加载日志源，核对状态后再保存。</p>}
    {notice && <Alert showIcon type="success" title={notice} />}
    <div className="form-actions">
      {dirty && <small>有未保存的修改</small>}
      {onReset && dirty && <Button onClick={async () => {
        if (await confirm('将恢复服务器上已保存的设置。', '放弃修改')) onReset()
      }}>放弃修改</Button>}
      {onCancel && <Button onClick={onCancel}>取消</Button>}
      <Button htmlType="submit" type="primary" disabled={disabled}>{pending ? '正在保存…' : source ? '保存日志源' : '保存主机'}</Button>
    </div>
  </form>
}
