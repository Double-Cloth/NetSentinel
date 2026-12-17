import { Icon } from '../../shared/ui/Icon'
import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { QueryState } from '../../shared/ui/QueryState'
import { formats, type Dataset } from '../datasets/types'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'

export function RecentDatasets({ onNavigate }: Pick<DatasetNavigation, 'onNavigate'>) {
  const query = useAPI<Page<Dataset>>('/datasets?limit=5')
  return <section className="panel" aria-labelledby="recent-datasets-heading">
    <div className="section-heading"><h2 id="recent-datasets-heading">最近日志输入</h2><a href="/datasets" onClick={event => onNavigate(event, '/datasets')}>查看数据集<Icon name="arrow" size={16} /></a></div>
    <QueryState {...query} retry={query.reload} />
    {query.data && (query.data.items.length === 0 ? <p className="overview-empty">尚无日志输入。请核对采集计划，或由管理员补录授权日志。</p> : <div className="table-scroll" role="region" aria-labelledby="recent-datasets-heading" tabIndex={0}>
      <table className="data-table responsive-table">
        <thead><tr><th scope="col">创建时间</th><th scope="col">来源主机</th><th scope="col">格式</th><th scope="col">输入方式</th><th scope="col">解析状态</th><th scope="col">有效 / 异常 / 忽略</th></tr></thead>
        <tbody>{query.data.items.map(dataset => <tr key={dataset.id}>
          <td data-label="创建时间">{formatTime(dataset.created_at_us)}</td>
          <th scope="row" data-label="来源主机"><a href={`/datasets/${dataset.id}`} onClick={event => onNavigate(event, `/datasets/${dataset.id}`)}>{dataset.source_host}</a></th>
          <td data-label="格式">{formats[dataset.format] ?? dataset.format}</td>
          <td data-label="输入方式">{dataset.batch ? '定时采集' : '手工补录'}</td>
          <td data-label="解析状态"><span className="state" data-tone={dataset.status === 'ready' ? 'success' : 'danger'}>{dataset.status === 'ready' ? '就绪' : '无有效事件，请查看诊断'}</span></td>
          <td data-label="有效 / 异常 / 忽略">{dataset.valid_lines} / {dataset.error_lines} / {dataset.ignored_lines}</td>
        </tr>)}</tbody>
      </table>
    </div>)}
  </section>
}
