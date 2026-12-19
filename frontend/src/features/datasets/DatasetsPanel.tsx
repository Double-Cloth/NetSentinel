import { ListHeading } from '../../shared/ui/ListHeading'
import { EditName, ResourceTable } from '../../shared/ui/ResourceTable'
import { ApiError } from '../../shared/api/client'
import { FilterForm, sourceField } from '../../shared/ui/FilterPanel'
import { column } from '../../shared/ui/column'
import { Button, Empty, Input, Select, Upload } from 'antd'
import { useRef, useState, type FormEvent } from 'react'
import { useAPI, requestAPI, errorMessage, formatTime, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { QueryState, PageControls, RefreshButton } from '../../shared/ui/QueryState'
import { formats, type Dataset } from './types'
import { pageURL, type Navigation } from '../../shared/ui/navigation'

export function DatasetsPanel({ session, search, onNavigate, go }: Navigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  const query = useAPI<Page<Dataset>>(`/datasets?${params}`, { retainOnRefresh: true, refreshAfterPurge: true })
  return <>
    <ListHeading title="数据集" action="补录授权日志" icon="upload">
      {session.permissions.includes('datasets.import') && (close => <UploadForm session={session} onImported={query.reload} onNavigate={onNavigate} close={close} />)}
    </ListHeading>
    <p className="page-description">按主机查看本页日志。打开数据集可核对原文和未能识别的行。</p>
    {params.has('log_source_id') && <p>当前仅显示选定日志源的采集批次。 <a href="/datasets" onClick={event => onNavigate(event, '/datasets')}>查看全部数据集</a></p>}
    <section className="panel" aria-labelledby="datasets-heading">
      <div className="section-heading"><h2 id="datasets-heading" tabIndex={-1}>数据集列表</h2><RefreshButton loading={query.loading} onClick={query.reload}>刷新数据集</RefreshButton></div>
      <FilterForm path="/datasets" params={params} go={go} label="筛选数据集" time fields={[
        { name: 'q', label: '名称、主机或数据集 ID' }, sourceField, { advanced: true, name: 'log_source_id', label: '日志源 ID' },
        { name: 'status', label: '状态', options: { ready: '就绪', failed: '无有效事件' } },
        { name: 'origin', label: '输入方式', options: { automatic: '定时采集', manual: '手工补录' } },
      ]} />
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<>暂无符合条件的数据集。{session.permissions.includes('datasets.import') ? '可点击上方「补录授权日志」添加文件。' : '请联系管理员配置日志来源或补录。'}</>} /> : <ResourceTable key={search} label="数据集列表" items={query.data.items}
            groupBy={item => item.source_host} identify={item => item.id} describe={item => item.source_host + ' · ' + formatTime(item.created_at_us)}
            reload={query.reload} disabled={!!query.error || query.loading}
            actions={item => <>
              <a href={'/datasets/' + item.id} onClick={event => onNavigate(event, '/datasets/' + item.id)}>查看详情</a>
              {item.status === 'ready' && <a href={'/tasks?dataset_id=' + item.id}
                onClick={event => onNavigate(event, '/tasks?dataset_id=' + item.id)}>分析任务</a>}
              {session.permissions.includes('datasets.edit') && <EditName path="/datasets" item={item} csrf={session.csrf_token} reload={query.reload} />}
            </>}
            commands={session.permissions.includes('datasets.delete') ? [{
              label: '删除数据集', group: '管理数据集', danger: true, removes: true,
              impact: '从列表和统计中移除，不能再复核、试跑或补录相同输入。保留原文、历史任务与证据。',
              run: item => requestAPI('/datasets/' + item.id, { method: 'DELETE' }, session.csrf_token),
            }] : []}
            columns={[
              { ...column('名称 / 格式'), rowScope: 'row',
                render: (_, dataset) => <>{dataset.display_name || formats[dataset.format]}<br /><span className="muted">{dataset.display_name && formats[dataset.format] + ' · '} {dataset.batch ? '定时采集' : '手工补录'}</span></> },
              { ...column('状态'),
                render: (_, dataset) => <span className="state" data-tone={dataset.status === 'ready' ? 'success' : 'danger'}>{dataset.status === 'ready' ? '就绪' : '无有效事件'}</span> },
              { ...column('有效 / 异常 / 忽略'),
                render: (_, dataset) => <>{dataset.valid_lines} / {dataset.error_lines} / {dataset.ignored_lines}</> },
              { ...column('创建时间'),
                render: (_, dataset) => formatTime(dataset.created_at_us) },
            ]} />}
        <PageControls page={query.data} onPage={value => go(pageURL('/datasets', params, value))} />
      </>}
    </section>
    {!session.permissions.includes('datasets.import') && <p className="muted">当前为只读访问，只有管理员可以补录日志。</p>}
  </>
}

function UploadForm({ session, onImported, onNavigate, close }: { close: () => void; session: Session; onImported: () => void; onNavigate: Navigation['onNavigate'] }) {
  const [host, setHost] = useState('')
  const [file, setFile] = useState<File>()
  const [format, setFormat] = useState('ssh_rfc3339')
  const [year, setYear] = useState('')
  const [timezone, setTimezone] = useState('')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<{ dataset: Dataset; reused: boolean } | null>(null)
  const [invalid, setInvalid] = useState('')
  const summary = useRef<HTMLParagraphElement>(null)
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    setError(''); setResult(null); setInvalid('')
    if (!(file instanceof File) || file.size > 4 * 1024 * 1024) {
      setError('请选择不超过 4 MiB 的授权 UTF-8 日志文件。')
      document.getElementById('upload-file')?.focus()
      return
    }
    const config = { format, source_host: host, ...(format === 'ssh_rfc3164' ? { year: Number(year), timezone } : {}) }
    const body = new FormData(); body.set('config', JSON.stringify(config)); body.set('file', file)
    setPending(true)
    try { setResult(await requestAPI('/datasets', { method: 'POST', body }, session.csrf_token)); onImported() }
    catch (failure) {
      const fields: Record<string, string> = { '/source_host': 'upload-host', '/year': 'upload-year', '/timezone': 'upload-timezone', '/file': 'upload-file', '/input': 'upload-file' }
      const key = failure instanceof ApiError ? failure.details?.[0]?.path : undefined
      const field = fields[key ?? ''] ?? ''
      setInvalid(field); setError(errorMessage(failure))
      window.requestAnimationFrame(() => (document.getElementById(field) ?? summary.current)?.focus())
    }
    finally { setPending(false) }
  }
  return <>
    <p>请选择已获授权的 UTF-8 日志。文件内容和解析设置都相同时，会沿用已有数据集。</p>
    <form data-unsaved={(!!file || !!host || !!year || !!timezone || format !== 'ssh_rfc3339') && !result} inert={pending} aria-busy={pending} onChange={() => { setResult(null); setError(''); setInvalid('') }} className="business-form split" method="post" action="/api/v1/datasets" encType="multipart/form-data" aria-label="补录授权日志" onSubmit={submit}>
      <div className="field"><label htmlFor="upload-format">日志格式（必填）</label><Select id="upload-format" value={format} onChange={value => { setFormat(value); setError(''); setResult(null) }}
          options={Object.entries(formats).map(([value, label]) => ({ value, label }))} /></div>
      <div className="field"><label htmlFor="upload-host">来源主机（必填）</label><Input id="upload-host" aria-invalid={invalid === 'upload-host' || undefined} name="source_host" value={host} onChange={event => setHost(event.target.value)} required maxLength={255} autoCapitalize="none" autoCorrect="off" spellCheck={false} aria-describedby="host-help" /><small id="host-help">SSH 须与日志中的主机名完全一致；Nginx 填写授权来源的稳定标识。</small></div>
      {format === 'ssh_rfc3164' && <>
        <div className="field"><label htmlFor="upload-year">日志年份（必填）</label><Input id="upload-year" aria-invalid={invalid === 'upload-year' || undefined} name="year" type="number" min="1" max="9999" step="1" value={year} onChange={event => setYear(event.target.value)} required /></div>
        <div className="field"><label htmlFor="upload-timezone">日志时区（必填）</label><Input id="upload-timezone" aria-invalid={invalid === 'upload-timezone' || undefined} name="timezone" value={timezone} onChange={event => setTimezone(event.target.value)} required placeholder="+08:00" aria-describedby="timezone-help" /><small id="timezone-help">使用 UTC、固定偏移（如 +08:00）或时区名（如 Asia/Shanghai）。</small></div>
      </>}
      <div className="field full"><label htmlFor="upload-file">日志文件（必填，最多 4 MiB）</label><Upload maxCount={1} beforeUpload={file => { setFile(file); setError(''); setResult(null); return false }}
        onRemove={() => { setFile(undefined); setResult(null); setError('') }}>
        <Button id="upload-file" aria-invalid={invalid === 'upload-file' || undefined}>选择日志文件</Button>
      </Upload></div>
      {file && <small>文件大小 {file.size.toLocaleString('zh-CN')} 字节</small>}
      <div className="form-actions">
        <Button disabled={pending} onClick={close}>{result ? '返回列表' : '取消'}</Button>
        <Button htmlType="submit" type="primary" loading={pending}>{pending ? '正在解析并保存…' : '补录文件'}</Button>
      </div>
      <p className="error-message" role="alert" ref={summary} tabIndex={-1}>{error}</p>
      {result && <div role="status"><p>{result.reused ? '已复用已有数据集。' : '日志已保存。'}{result.dataset.status === 'failed' ? '未识别到可分析的日志，请查看异常行并核对格式。' : `有效 ${result.dataset.valid_lines} 行，异常 ${result.dataset.error_lines} 行，忽略 ${result.dataset.ignored_lines} 行。`}</p><a href={`/datasets/${result.dataset.id}`} onClick={event => onNavigate(event, `/datasets/${result.dataset.id}`)}>查看本次数据集</a></div>}
    </form>
  </>
}
