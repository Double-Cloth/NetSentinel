import { DetailDialog } from '../../shared/ui/DetailDialog'
import { displayValue } from './explainFinding'
import { column } from '../../shared/ui/column'
import { Table } from 'antd'
import { formatTime } from '../../shared/api/business'
import type { Navigation } from '../../shared/ui/navigation'

interface TimelineItem {
  ordinal: number; event_index?: number; event_time_us: number; stage_id?: string; dataset_id: string; reference?: string
  raw_ref: { file_id?: string; line_no: number }
  isTrigger?: boolean; kind?: string; src_ip?: string; username?: string
}

export function EvidenceTimeline({ items, onNavigate }: { items: TimelineItem[] } & Pick<Navigation, 'onNavigate'>) {
  const investigation = !!items[0]?.reference
  return <div className="table-scroll" role="region" aria-label={investigation ? '调查时间线' : '证据时间线'} tabIndex={0}>
    <Table className="data-table responsive-table" pagination={false} rowKey="ordinal" dataSource={items}
      columns={[
        { ...column(investigation ? '引用 / 来源' : '证据 / 输入序号'), rowScope: 'row',
          render: (_, item) => item.reference ?? <>{item.isTrigger && <strong>触发告警 · </strong>}{item.ordinal} / #{item.event_index}</> },
        { ...column('本地时间 / 阶段'),
          render: (_, item) => <>{formatTime(item.event_time_us)}<br />{item.stage_id === 'start' ? '开始阶段（start）' : item.stage_id === 'finish' ? '完成阶段（finish）' : item.kind ? displayValue('kind', item.kind) : '检测时段内的记录'}</> },
        { ...column('来源 / 原始位置'),
          render: (_, item) => {
            const target = `/datasets/${item.dataset_id}?view=lines&line=${item.raw_ref.line_no}`
            return <>{item.src_ip && <>{item.src_ip} · {item.username ?? ''}<br /></>}<a href={target} onClick={event => onNavigate(event, target)}>查看原始第 {item.raw_ref.line_no} 行</a><DetailDialog title="数据集编号"><code>{item.dataset_id}</code></DetailDialog></>
          } },
      ]} />
  </div>
}
