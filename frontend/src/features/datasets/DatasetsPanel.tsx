import { column } from '../../shared/ui/column'
import { Button, Empty, Input, Select, Table, Upload } from 'antd'
import { FilterSelect } from '../../shared/ui/FilterSelect'
import { useRef, useState, type FormEvent, type MouseEvent } from 'react'
import { useAPI, requestAPI, errorMessage, formatTime, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { QueryState, Pagination } from '../../shared/ui/QueryState'
import { formats, type Dataset } from './types'

export interface DatasetNavigation {
  onNavigate: (event: MouseEvent<HTMLAnchorElement>, target: string) => void
  go: (target: string) => void
}

export function DatasetsPanel({ session, search, onNavigate, go }: DatasetNavigation & { session: Session; search: string }) {
  const params = new URLSearchParams(search)
  if (!params.has('limit')) params.set('limit', '25')
  const query = useAPI<Page<Dataset>>(`/datasets?${params}`)
  const offset = Number(params.get('offset') ?? 0)
  return <>
    <p className="page-description">查看定时采集批次、补录快照、事件和原文。</p>
    {params.has('log_source_id') && <p>当前仅显示选定日志源的采集批次。 <a href="/datasets" onClick={event => onNavigate(event, '/datasets')}>查看全部数据集</a></p>}
    <search><form key={search} className="filter-form" method="get" action="/datasets" aria-label="筛选数据集" onSubmit={event => {
      event.preventDefault(); const source = new FormData(event.currentTarget).get('source'); const next = new URLSearchParams(); if (source) next.set('source', String(source)); const id = params.get('log_source_id'); if (id) next.set('log_source_id', id); go('/datasets' + (next.size ? '?' + next : ''))
    }}><div className="field"><label htmlFor="dataset-source">日志来源</label><FilterSelect id="dataset-source" name="source" defaultValue={params.get('source') ?? ''}
          options={[{ value: '', label: '全部来源' }, { value: 'ssh', label: 'SSH' }, { value: 'nginx', label: 'Nginx' }]} /></div><Button htmlType="submit" type="primary">筛选数据集</Button><Button htmlType="reset" onClick={() => go('/datasets')}>清除筛选</Button></form></search>
    <section className="panel" aria-labelledby="datasets-heading">
      <div className="section-heading"><h2 id="datasets-heading">数据集列表</h2><Button loading={query.loading} onClick={query.reload}>刷新数据集</Button></div>
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={<>暂无符合条件的数据集。{session.permissions.includes('datasets.import') ? '可在下方补录授权日志。' : '请联系管理员配置日志来源或补录。'}</>} /> : <div className="table-scroll" role="region" aria-label="数据集列表" tabIndex={0}>
          <Table className="data-table responsive-table" pagination={false} rowKey="id" dataSource={query.data.items}
            columns={[
              { ...column('来源主机 / 格式'), rowScope: 'row',
                render: (_, dataset) => <>{dataset.source_host}<br /><span className="muted">{formats[dataset.format] ?? dataset.format} · {dataset.batch ? '定时采集' : '手工补录'}</span></> },
              { ...column('状态'),
                render: (_, dataset) => <span className="state" data-tone={dataset.status === 'ready' ? 'success' : 'danger'}>{dataset.status === 'ready' ? '就绪' : '无有效事件'}</span> },
              { ...column('有效 / 异常 / 忽略'),
                render: (_, dataset) => <>{dataset.valid_lines} / {dataset.error_lines} / {dataset.ignored_lines}</> },
              { ...column('创建时间'),
                render: (_, dataset) => formatTime(dataset.created_at_us) },
              { ...column('操作'),
                render: (_, dataset) => <a href={`/datasets/${dataset.id}`} onClick={event => onNavigate(event, `/datasets/${dataset.id}`)}>查看详情</a> },
            ]} /></div>}
        <Pagination offset={offset} count={query.data.items.length} pageSize={query.data.limit} hasMore={query.data.has_more} onPage={value => { params.set('offset', String(value)); go(`/datasets?${params}`) }} />
      </>}
    </section>
    {session.permissions.includes('datasets.import') ? <UploadForm session={session} onImported={query.reload} onNavigate={onNavigate} /> : <p className="muted">当前为只读访问，只有管理员可以补录日志。</p>}
  </>
}

function UploadForm({ session, onImported, onNavigate }: { session: Session; onImported: () => void; onNavigate: DatasetNavigation['onNavigate'] }) {
  const [file, setFile] = useState<File>()
  const [format, setFormat] = useState('ssh_rfc3339')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<{ dataset: Dataset; reused: boolean } | null>(null)
  const summary = useRef<HTMLParagraphElement>(null)
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const values = new FormData(event.currentTarget)
    setError(''); setResult(null)
    if (!(file instanceof File) || file.size > 4 * 1024 * 1024) {
      setError('请选择不超过 4 MiB 的授权 UTF-8 日志文件。')
      window.requestAnimationFrame(() => summary.current?.focus())
      return
    }
    const config = { format, source_host: values.get('source_host'), ...(format === 'ssh_rfc3164' ? { year: Number(values.get('year')), timezone: values.get('timezone') } : {}) }
    const body = new FormData(); body.set('config', JSON.stringify(config)); body.set('file', file)
    setPending(true)
    try { setResult(await requestAPI('/datasets', { method: 'POST', body }, session.csrf_token)); onImported() }
    catch (failure) { setError(errorMessage(failure)); window.requestAnimationFrame(() => summary.current?.focus()) }
    finally { setPending(false) }
  }
  return <section className="panel" aria-labelledby="upload-heading">
    <h2 id="upload-heading" tabIndex={-1}>补录授权日志</h2>
    <p>文件以不可变快照保存，完全相同的内容和解析参数复用已有输入。最多 4 MiB，UTF-8 编码；无有效事件时保留诊断。</p>
    <form inert={pending} aria-busy={pending} onChange={() => { setResult(null); setError('') }} className="business-form split" method="post" action="/api/v1/datasets" encType="multipart/form-data" aria-labelledby="upload-heading" onSubmit={submit}>
      <div className="field"><label htmlFor="upload-format">日志格式（必填）</label><Select id="upload-format" value={format} onChange={value => { setFormat(value); setError(''); setResult(null) }}
          options={Object.entries(formats).map(([value, label]) => ({ value, label }))} /></div>
      <div className="field"><label htmlFor="upload-host">来源主机（必填）</label><Input id="upload-host" name="source_host" required maxLength={255} autoCapitalize="none" autoCorrect="off" spellCheck={false} aria-describedby="host-help" /><small id="host-help">SSH 须与日志中的主机名完全一致；Nginx 填写授权来源的稳定标识。</small></div>
      {format === 'ssh_rfc3164' && <>
        <div className="field"><label htmlFor="upload-year">日志年份（必填）</label><Input id="upload-year" name="year" type="number" min="1" max="9999" step="1" required /></div>
        <div className="field"><label htmlFor="upload-timezone">日志时区（必填）</label><Input id="upload-timezone" name="timezone" required placeholder="+08:00" aria-describedby="timezone-help" /><small id="timezone-help">使用 UTC 或固定偏移，例如 +08:00；不会按浏览器时区推断。</small></div>
      </>}
      <div className="field full"><label htmlFor="upload-file">日志文件（必填，最多 4 MiB）</label><Upload maxCount={1} beforeUpload={file => { setFile(file); setError(''); setResult(null); return false }}
        onRemove={() => { setFile(undefined); setResult(null); setError('') }}>
        <Button id="upload-file">选择日志文件</Button>
      </Upload></div>
      <Button htmlType="submit" type="primary" loading={pending}>{pending ? '正在解析并保存…' : '补录文件'}</Button>
      <p className="error-message" role="alert" ref={summary} tabIndex={-1}>{error}</p>
      {result && <div role="status"><p>{result.reused ? '已复用已有数据集。' : '已保存不可变数据集。'}{result.dataset.status === 'failed' ? '没有有效事件，请查看解析诊断。' : `有效 ${result.dataset.valid_lines} 行，异常 ${result.dataset.error_lines} 行，忽略 ${result.dataset.ignored_lines} 行。`}</p><a href={`/datasets/${result.dataset.id}`} onClick={event => onNavigate(event, `/datasets/${result.dataset.id}`)}>查看本次数据集</a></div>}
    </form>
  </section>
}
