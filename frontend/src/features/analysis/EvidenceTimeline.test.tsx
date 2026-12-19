import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { EvidenceTimeline } from './EvidenceTimeline'
import { AlertFinding, FindingSummary } from './FindingSummary'
import type { Finding } from './types'

afterEach(() => vi.restoreAllMocks())

it('沙箱与正式告警只展示一次分组，发布版本暂不可用时仍能定位触发证据', () => {
  const finding = {
    rule_id: 'R-001', rule_version: 1, severity: 'medium', detection_type: 'count', threshold: 5, actual_count: 5,
    window_start_us: 0, window_end_us: 300_000_000, first_evidence_time_us: 1, trigger_event_id: 'end',
    group_fields: ['source_host'], group_values: ['lab-gateway'],
    evidence: [{ event_id: 'end', event_index: 5, event_time_us: 10, raw_ref: { file_id: 'a', line_no: 9, raw_hash: 'sample' } }],
  } as Finding
  const query = vi.spyOn(business, 'useAPI').mockReturnValue({ loading: false, data: undefined, error: '连接失败', reload: vi.fn() })
  const trial = renderToStaticMarkup(<FindingSummary finding={{ ...finding, rule_version: 0 }} />)
  expect(query).not.toHaveBeenCalled()
  expect(trial).toContain('实际计数 5')
  const alert = renderToStaticMarkup(<AlertFinding finding={finding} onNavigate={vi.fn()} />)
  expect(query.mock.calls.map(([path]) => path)).toEqual(['/rules/R-001/versions/1'])
  expect(alert).toContain('重新加载')
  expect(alert).toContain('证据 1 · 原始第 9 行')
  for (const html of [trial, alert]) expect(html.match(/lab-gateway/g)).toHaveLength(1)
})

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
  expect(html).toContain('1970-01-01 00:00:01.000 本地时间')
})
