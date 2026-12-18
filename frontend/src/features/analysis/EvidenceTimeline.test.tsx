import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import { EvidenceTimeline } from './EvidenceTimeline'

it('跨批次证据按各自数据集定位原文，小屏列名与触发阶段同时保留', () => {
  const html = renderToStaticMarkup(<EvidenceTimeline onNavigate={vi.fn()} items={[
    { ordinal: 1, event_index: 20, dataset_id: 'previous', raw_ref: { file_id: 'a', line_no: 77 }, event_time_us: 0, stage_id: 'start' },
    { ordinal: 2, event_index: 21, dataset_id: 'current', raw_ref: { file_id: 'b', line_no: 3 }, event_time_us: 1000000, stage_id: 'finish', isTrigger: true },
  ]} />)
  expect(html).toContain('/datasets/previous?view=lines&amp;line=77')
  expect(html).toContain('/datasets/current?view=lines&amp;line=3')
  expect(html).toContain('data-label="来源 / 原始位置"')
  expect(html).toContain('触发告警')
  expect(html).toContain('完成阶段（finish）')
  expect(html).toContain('1970-01-01 00:00:01.000 UTC')
})
