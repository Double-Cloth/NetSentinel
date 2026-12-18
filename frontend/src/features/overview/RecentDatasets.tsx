import { column } from '../../shared/ui/column'
import { Empty, Table } from 'antd'
import { Icon } from '../../shared/ui/Icon'
import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { QueryState } from '../../shared/ui/QueryState'
import { formats, type Dataset } from '../datasets/types'
import type { Navigation } from '../../shared/ui/navigation'

export function RecentDatasets({ onNavigate }: Pick<Navigation, 'onNavigate'>) {
  const query = useAPI<Page<Dataset>>('/datasets?limit=5', { refreshAfterPurge: true, retainOnRefresh: true })
  return <section className="panel" aria-labelledby="recent-datasets-heading">
    <div className="section-heading"><h2 id="recent-datasets-heading">最近日志输入</h2><a href="/datasets" onClick={event => onNavigate(event, '/datasets')}>查看数据集<Icon name="arrow" size={16} /></a></div>
    <QueryState {...query} retry={query.reload} />
    {query.data && (query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="尚无日志输入。请核对采集计划，或由管理员补录授权日志。" /> : <div className="table-scroll" role="region" aria-labelledby="recent-datasets-heading" tabIndex={0}>
      <Table className="data-table responsive-table" pagination={false} rowKey="id" dataSource={query.data.items}
        columns={[
          { ...column('创建时间'),
            render: (_, dataset) => formatTime(dataset.created_at_us) },
          { ...column('来源主机'), rowScope: 'row',
            render: (_, dataset) => <a href={`/datasets/${dataset.id}`} onClick={event => onNavigate(event, `/datasets/${dataset.id}`)}>{dataset.source_host}</a> },
          { ...column('格式'),
            render: (_, dataset) => formats[dataset.format] ?? dataset.format },
          { ...column('输入方式'),
            render: (_, dataset) => dataset.batch ? '定时采集' : '手工补录' },
          { ...column('解析状态'),
            render: (_, dataset) => <span className="state" data-tone={dataset.status === 'ready' ? 'success' : 'danger'}>{dataset.status === 'ready' ? '就绪' : '无有效事件，请查看诊断'}</span> },
          { ...column('有效 / 异常 / 忽略'),
            render: (_, dataset) => <>{dataset.valid_lines} / {dataset.error_lines} / {dataset.ignored_lines}</> },
        ]} />
    </div>)}
  </section>
}
