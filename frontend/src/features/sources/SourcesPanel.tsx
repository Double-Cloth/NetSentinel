import { diagnostic } from '../../shared/api/diagnostics'
import { ResourceTable, type RowCommand } from '../../shared/ui/ResourceTable'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { useConfirm } from '../../shared/ui/useConfirm'
import { column } from '../../shared/ui/column'
import { Alert, Button, Checkbox, Empty, Input, Select } from 'antd'
import { Icon } from '../../shared/ui/Icon'
import { useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../../shared/api/client'
import { errorMessage, formatTime, jsonRequest, requestAPI, useAPI, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { CreateButton, PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { classifications, formats } from '../datasets/types'

interface SourceInput {
  name: string
  format: string
  year?: number
  timezone?: string
  interval_seconds: number
  enabled: boolean
}

interface Source extends SourceInput {
  id: string
  row_version: number
  health: 'pending' | 'uncollected' | 'healthy' | 'backlogged' | 'failed' | 'disabled' | 'deleted'
  last_success_at_us: number | null
  last_success_age_us: number | null
  next_collection_at_us: number | null
  last_error: { code: string; phase: string; message: string } | null
  next_offset: number
  next_line: number
  generation?: string
}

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

const sourceHealth = { pending: '待授权', uncollected: '尚未采集', healthy: '运行正常', backlogged: '采集积压', failed: '采集失败', disabled: '已停用' }
const healthLabels = { ...sourceHealth, deleted: '已删除' }
const attemptLabels = { queued: '排队中', running: '读取与处理', succeeded: '已完成', failed: '失败' }
const attemptKinds = { scheduled: '定时采集', retry: '手动重试', test: '连接测试' }

const sourcePath = '/sources'
function utcTime(value: number | null) { return value === null ? '—' : formatTime(value) }
const refreshSources = () => true
function pendingAttempt(attempt: Attempt) { return attempt.status === 'queued' || attempt.status === 'running' }
function pendingAttempts(page: Page<Attempt>) { return page.items.some(pendingAttempt) }

function SourceHealth({ health }: Pick<Source, 'health'>) {
  const tone = health === 'failed' ? 'danger' : health === 'backlogged' ? 'warning' : health === 'healthy' ? 'success' : undefined
  return <span className="state" data-tone={tone}>{healthLabels[health]}</span>
}

export function RecentSources({ session, onNavigate }: Pick<Navigation, 'onNavigate'> & { session: Session }) {
  const query = useAPI<Page<Source>>('/log-sources?order=attention&limit=3', { pollWhen: refreshSources })
  return <section className="panel sources-preview" aria-labelledby="recent-sources-heading">
    <div className="section-heading"><h2 id="recent-sources-heading">日志源状态</h2><a href={sourcePath} onClick={event => onNavigate(event, sourcePath)}>查看全部来源<Icon name="arrow" size={16} /></a></div>
    <QueryState {...query} retry={query.reload} />
    {query.data && (query.data.items.length === 0
      ? <div className="overview-empty">
          <Icon name="database" size={26} /><strong>尚未配置日志源</strong>
          {session.permissions.includes('sources.manage')
            ? <a href={sourcePath} onClick={event => onNavigate(event, sourcePath)}>添加授权来源<Icon name="arrow" size={16} /></a>
            : '请联系管理员配置采集。'}
        </div>
      : <ul className="recent-list">{query.data.items.map(source => {
        const url = sourcePath + '/' + source.id
        const age = source.last_success_age_us
        return <li key={source.id}>
          <a href={url} onClick={event => onNavigate(event, url)}>{source.name}</a>
          <SourceHealth health={source.health} />
          <div className="source-times">
            <span>最近成功 {utcTime(source.last_success_at_us)}</span>
            <span>下次采集 {source.enabled ? utcTime(source.next_collection_at_us) : '已停用'}</span>
          </div>
          {age != null && <small>{Math.floor(age / 1e6)} 秒前成功</small>}
          {source.enabled && source.last_error && <strong className="attention">{source.last_error.message}</strong>}
        </li>
      })}</ul>)}
  </section>
}

function SourcesTable({ query, onNavigate, session, onPage, adding }: Pick<Navigation, 'onNavigate'> & {
  query: ReturnType<typeof useAPI<Page<Source>>>
  session: Session; onPage: (offset: number) => void; adding: boolean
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
    <QueryState {...query} retry={reload} />
    {data && (data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的日志源。" /> :
      <ResourceTable label="日志源状态表" items={data.items} identify={source => source.id} describe={source => source.name}
        reload={reload} disabled={adding || !!error}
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
  const [adding, setAdding] = useState(false)
  const confirm = useConfirm()
  const params = new URLSearchParams(search)
  const query = useAPI<Page<Source>>('/log-sources?' + params, { pollWhen: refreshSources })
  return <>
    <p className="page-description">检查采集计划与最近成功时间。进入日志源可查看执行记录、积压与失败原因。</p>
    <section className="panel" aria-labelledby="sources-heading">
      <div className="section-heading"><h2 id="sources-heading" tabIndex={-1}>主机列表</h2>
        <div className="actions">
          <RefreshButton loading={query.loading} onClick={query.reload}>刷新状态</RefreshButton>
          {session.permissions.includes('sources.manage') && <CreateButton icon={<Icon name={adding ? 'close' : 'plus'} size={16} />} type={adding ? 'default' : 'primary'} aria-expanded={adding} onClick={async () => {
            if (adding && document.querySelector('form[data-unsaved="true"]') && !await confirm('尚未保存的主机设置将丢失。', '放弃添加')) return
            setAdding(!adding)
            if (!adding) window.requestAnimationFrame(() => document.getElementById('source-name')?.focus())
          }}>{adding ? '取消添加' : '添加主机'}</CreateButton>}
        </div></div>
      {adding && session.permissions.includes('sources.manage') && <>
        <h3 id="create-source-heading">添加主机</h3>
        <SourceForm session={session} onSaved={source => go(sourcePath + '/' + source.id)} />
      </>}
      <FilterForm path={sourcePath} params={params} go={go} label="筛选主机" fields={[
        { name: 'q', label: '主机名或 ID' }, { name: 'format', label: '日志格式', options: formats },
        { name: 'health', label: '采集状态', options: sourceHealth },
        { name: 'order', label: '排序', placeholder: '按名称', options: { attention: '异常优先' } },
      ]} />
      <SourcesTable key={search} query={query} session={session} adding={adding} onNavigate={onNavigate} onPage={value => go(pageURL(sourcePath, params, value))} />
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
    <QueryState {...query} retry={query.reload} />
    <div className="source-workspace">
      {query.data && <section className="panel" aria-labelledby="source-heading">
        <div className="section-heading"><h2 id="source-heading">{query.data.name}</h2><RefreshButton loading={query.loading || attempts.loading} onClick={() => { query.reload(); attempts.reload() }}>刷新状态</RefreshButton></div>
        {query.data.health === 'pending' && managed && <p className="stage-note">请在采集设置中绑定部署授权条目，再测试连接。</p>}
        <p>{formats[query.data.format]} · <SourceHealth health={query.data.health} />{!deleted && <> · 每 {query.data.interval_seconds} 秒</>}</p>
        <p>最近成功 {utcTime(query.data.last_success_at_us)}{!deleted && <><br />下次采集 {utcTime(query.data.next_collection_at_us)}</>}</p>
        {query.data.last_error && <p className="error-message">{query.data.last_error.message}</p>}
        <p>已读取到第 {query.data.next_offset} 字节{!deleted && <> · 下次读取第 {query.data.next_line} 行</>}</p>
        {query.data.generation && <details><summary>采集文件标识</summary><code>{query.data.generation}</code></details>}
        <p><a href={'/datasets?log_source_id=' + id} onClick={event => onNavigate(event, '/datasets?log_source_id=' + id)}>查看此来源的采集批次</a></p>
        {managed ? <div className="form-actions">
          {session.permissions.includes('sources.test') && <Button type={!query.data.enabled && query.data.health !== 'pending' ? 'primary' : 'default'} disabled={!!pending || !!query.error || query.data.health === 'pending'} onClick={() => query.data && void submit('test', query.data)}>{pending === 'test' ? '正在提交…' : '测试连接与预览'}</Button>}
          {session.permissions.includes('sources.retry') && <Button type={query.data.health === 'failed' ? 'primary' : 'default'} disabled={!!pending || !!query.error || !query.data.enabled} onClick={() => query.data && void submit('retry', query.data)}>{pending === 'retry' ? '正在提交…' : '重试采集'}</Button>}
        </div> : <p className="muted">{deleted ? '主机已删除，仅保留历史记录。' : '当前为只读访问。'}</p>}
        <p ref={summary} tabIndex={-1} role="alert" className="error-message">{error}</p>
      </section>}
      {managed && query.data && <section className="panel" aria-labelledby="edit-source-heading">
        <div className="section-heading"><h2 id="edit-source-heading">编辑采集设置</h2></div>
        <SourceForm session={session} stale={!!query.error} source={query.data} onSaved={() => { query.reload(); attempts.reload() }} />
      </section>}
    </div>
    {selected && <AttemptDetail key={selected} path={apiPath + '/attempts/' + encodeURIComponent(selected)} onNavigate={onNavigate} />}
    <section className="panel" aria-labelledby="attempts-heading">
      <h2 id="attempts-heading">采集与测试记录</h2>
      <FilterForm path={url} params={params} go={go} label="筛选记录" time fields={[
        { name: 'kind', label: '类型', options: attemptKinds }, { name: 'status', label: '结果', options: attemptLabels },
      ]} />
      <QueryState {...attempts} retry={attempts.reload} />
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
    <h2 id="attempt-heading" tabIndex={-1}>执行详情</h2><QueryState {...query} retry={query.reload} />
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

function SourceForm({ session, source, onSaved, stale }: { session: Session; stale?: boolean; source?: Source; onSaved: (source: Source) => void }) {
  const confirm = useConfirm()
  const [dirty, setDirty] = useState(false)
  const canBind = !source || source.health === 'pending'
  const options = useAPI<Option[]>('/log-sources/options', { enabled: canBind })
  const [ref, setRef] = useState('')
  const selectedRef = options.data?.some(option => option.source_ref === ref) ? ref : ''
  const [format, setFormat] = useState(source?.format ?? 'ssh_rfc3339')
  const [version, setVersion] = useState(source?.row_version)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [invalid, setInvalid] = useState('')
  const [conflict, setConflict] = useState(false)
  const [notice, setNotice] = useState('')
  const summary = useRef<HTMLParagraphElement>(null)
  const request = useRef<{ signature: string; key: string }>(null)
  const title = source ? 'edit-source-heading' : 'create-source-heading'

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || stale || conflict) return
    const data = new FormData(event.currentTarget)
    const input: SourceInput = { name: String(data.get('name')).trim(), format, interval_seconds: Number(data.get('interval_seconds')),
      enabled: data.get('enabled') === 'on', ...(format === 'ssh_rfc3164' && { year: Number(data.get('year')), timezone: String(data.get('timezone')).trim() }) }
    if (selectedRef && !await confirm('保存后此主机将固定使用所选授权条目，不能更换绑定。', '绑定授权条目', false)) return
    if (input.enabled !== !!source?.enabled && !await confirm(input.enabled
      ? '将按计划拉取日志，匹配的规则可能创建告警并触发通知。'
      : '将停止后续定时采集，保留已有批次和告警。', input.enabled ? '启用采集' : '停用采集', !input.enabled)) return
    const payload = { ...input, ...(source && { row_version: version }), ...(canBind && { source_ref: selectedRef }) }
    const signature = JSON.stringify(payload)
    const key = request.current?.signature === signature ? request.current.key : crypto.randomUUID()
    request.current = { signature, key }
    setPending(true); setError(''); setNotice(''); setInvalid(''); setConflict(false)
    try {
      const updated = await requestAPI<Source>('/log-sources' + (source ? '/' + source.id : ''), jsonRequest(source ? 'PATCH' : 'POST', payload, source ? undefined : key), session.csrf_token)
      request.current = null
      setDirty(false); setVersion(updated.row_version)
      setNotice(updated.health === 'pending' ? '主机已保存。请绑定部署授权条目。' : updated.enabled ? '采集计划已保存，请在采集记录中核对结果。' : '已保存。建议测试连接后启用采集。')
      onSaved(updated)
    } catch (failure) {
      setError(errorMessage(failure))
      if (failure instanceof ApiError) {
        setInvalid(failure.details?.[0]?.path ?? '')
        if (failure.code === 'SOURCE_ALREADY_BOUND') {
          setRef(''); options.reload()
        } else setConflict(!!source && failure.status === 409)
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

  return <form data-unsaved={dirty} onChange={() => setDirty(true)} inert={pending} aria-busy={pending} className="business-form split" method="post" action="/api/v1/log-sources" aria-labelledby={title} onSubmit={submit} onInput={() => { setInvalid(''); setNotice('') }}>
    <div className="field"><label htmlFor="source-name">来源主机名（必填）</label>
      <Input id="source-name" name="name" required maxLength={128} defaultValue={source?.name} spellCheck={false} {...field('/name')} />
      <small>SSH 须与日志中的主机名一致，Nginx 使用稳定的来源标识。</small></div>
    <div className="field"><label htmlFor="source-format">解析格式（必填）</label><Select id="source-format" value={format} onChange={value => { setDirty(true); setFormat(value); setInvalid(''); setNotice('') }} {...field('/format')}
          options={Object.entries(formats).map(([value, label]) => ({ value, label }))} /></div>
    {format === 'ssh_rfc3164' && <>
      <div className="field"><label htmlFor="source-year">日志年份（必填）</label><Input id="source-year" name="year" type="number" min={1} max={9999} defaultValue={source?.year} required {...field('/year')} /></div>
      <div className="field"><label htmlFor="source-timezone">日志时区（必填）</label><Input id="source-timezone" name="timezone" defaultValue={source?.timezone} required {...field('/timezone')} /><small>例如 Asia/Shanghai。</small></div>
    </>}
    <div className="field"><label htmlFor="source-interval">间隔秒数（30–3600，必填）</label>
      <Input id="source-interval" name="interval_seconds" type="number" min={30} max={3600} required defaultValue={source?.interval_seconds ?? 60} {...field('/interval_seconds')} /></div>
    {canBind && <div className="field">
      <div className="field-heading">
        <label htmlFor="source-ref">部署授权条目</label>
        <RefreshButton loading={options.loading} onClick={options.reload}>刷新授权条目</RefreshButton>
      </div>
      <Select id="source-ref" value={selectedRef} disabled={!options.data?.length}
        onChange={value => { setDirty(true); setRef(value); setInvalid(''); setNotice('') }} {...field('/source_ref')}
          options={[{ value: '', label: '暂不绑定' }, ...(options.data ?? []).map(option => ({ value: option.source_ref, label: option.label }))]} />
      <QueryState {...options} retry={options.reload} />
      {options.data?.length === 0 && <small>暂无可用条目。请联系部署者更新 sources.json 并重启 API 服务。</small>}
      <small>{selectedRef ? '保存后无法更换绑定，请核对目标主机。' : '可先保存主机，之后在详情页绑定授权条目，再测试连接或启用采集。'}</small>
    </div>}
    <div className="field full">
      <Checkbox key={selectedRef} disabled={canBind && !selectedRef} id="source-enabled" name="enabled"
        aria-describedby={source?.generation ? undefined : 'source-first-read'} defaultChecked={source?.enabled ?? false}>启用定时采集</Checkbox>
      {!source?.generation && <small id="source-first-read">首次采集会从头读取已有日志，历史记录也可能触发告警。</small>}
    </div>
    <Button htmlType="submit" type="primary" disabled={pending || stale || conflict}>{pending ? '正在保存…' : source ? '保存日志源' : '保存主机'}</Button>
    <p id={title + '-error'} ref={summary} tabIndex={-1} role="alert" className="error-message">{error}</p>
    {conflict && source && <Button disabled={pending} onClick={async () => {
      setPending(true)
      try {
        const current = await requestAPI<Source>('/log-sources/' + source.id)
        setVersion(current.row_version); setConflict(false); setError(''); setNotice('已读取最新版本，原输入已保留。核对后可再次保存。')
      } catch (failure) { setError(errorMessage(failure)) } finally { setPending(false) }
    }}>读取最新版本并保留输入</Button>}
    {stale && <p className="muted">请先重新加载日志源，核对状态后再保存。</p>}
    {notice && <Alert showIcon type="info" title={notice} />}
  </form>
}
