import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { QueryState } from '../../shared/ui/QueryState'
import type { Dataset } from '../datasets/types'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'

export function RecentDatasets({ onNavigate }: Pick<DatasetNavigation, 'onNavigate'>) {
  const query = useAPI<Page<Dataset>>('/datasets?limit=5')
  return <section className="panel" aria-labelledby="recent-datasets-heading">
    <div className="section-heading"><h2 id="recent-datasets-heading">最近日志输入</h2><a href="/datasets" onClick={event => onNavigate(event, '/datasets')}>查看数据集</a></div>
    <QueryState {...query} retry={query.reload} />
    {query.data && (query.data.items.length === 0 ? <p className="overview-empty">尚无日志输入。请核对采集计划，或由管理员补录授权日志。</p> : <ul className="recent-list">{query.data.items.map(dataset => <li key={dataset.id}><a href={`/datasets/${dataset.id}`} onClick={event => onNavigate(event, `/datasets/${dataset.id}`)}>{dataset.source_host}</a><span>{dataset.status === 'ready' ? `就绪 · ${dataset.valid_lines} 个事件` : '无有效事件，请查看诊断'} · {formatTime(dataset.created_at_us)}</span></li>)}</ul>)}
  </section>
}
