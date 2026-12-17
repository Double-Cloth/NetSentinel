import { formatTime } from '../../shared/api/business'
import type { DatasetNavigation } from '../datasets/DatasetsPanel'

export interface TimelineItem {
  ordinal: number; event_index: number; event_time_us: number; stage_id?: string; dataset_id: string
  raw_ref: { file_id: string; line_no: number }
  isTrigger?: boolean; kind?: string; src_ip?: string; username?: string
}

export function EvidenceTimeline({ items, onNavigate }: { items: TimelineItem[] } & Pick<DatasetNavigation, 'onNavigate'>) {
  return <div className="table-scroll" role="region" aria-label="证据时间线" tabIndex={0}>
    <table className="data-table responsive-table"><thead><tr><th scope="col">证据 / 输入序号</th><th scope="col">UTC 时间 / 阶段</th><th scope="col">来源 / 原始位置</th></tr></thead>
      <tbody>{items.map(item => {
        const target = `/datasets/${item.dataset_id}?view=lines&line=${item.raw_ref.line_no}`
        return <tr key={item.ordinal}><th scope="row" data-label="证据 / 输入序号">{item.isTrigger && <strong>触发告警 · </strong>}{item.ordinal} / #{item.event_index}</th>
          <td data-label="UTC 时间 / 阶段">{formatTime(item.event_time_us)}<br />{item.stage_id === 'start' ? '开始阶段（start）' : item.stage_id === 'finish' ? '完成阶段（finish）' : item.kind ?? '窗口证据'}</td>
          <td data-label="来源 / 原始位置">{item.src_ip && <>{item.src_ip} · {item.username ?? ''}<br /></>}<a href={target} onClick={event => onNavigate(event, target)}>查看原始第 {item.raw_ref.line_no} 行</a><br /><code>{item.dataset_id}</code></td>
        </tr>
      })}</tbody>
    </table>
  </div>
}
