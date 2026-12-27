import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { InvestigationPanel } from './InvestigationPanel'
import type { Alert } from './types'

afterEach(() => vi.restoreAllMocks())

function renderHistory(partial: boolean) {
  const entry = {
    id: 'old', actor_id: 'operator', goal: 'related', status: partial ? 'inconclusive' : 'succeeded',
    reason: partial ? '调查已达请求次数上限' : '报告已核验', created_at_us: 1_000_000,
  }
  const report = {
    decision: partial ? 'inconclusive' : 'related', partial, summary: '历史调查摘要', refs: [], timeline: [],
    hypothesis: '自动任务或配置错误', alternative: '也可能来自人工操作', missing: '仍需确认来源。',
    check: '核对来源及访问授权', draft: '已保存的历史草稿',
  }
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/investigations/old' ? { ...entry, facts: {}, report } : { items: [entry], has_more: false },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  return renderToStaticMarkup(<InvestigationPanel alert={{ id: 'alert' } as Alert} onNavigate={vi.fn()} fill={vi.fn()}
    session={{ user: { id: 'reader', username: 'reader', role: 'auditor' }, permissions: [], csrf_token: '' }} />)
}

it('旧报告保留原有的解释、建议和草稿，审计者没有写入口', () => {
  const html = renderHistory(false)
  expect(html).toMatch(/事件经过.*历史调查摘要.*自动任务或配置错误。也可能来自人工操作。.*建议处置.*核对来源及访问授权.*已保存的历史草稿.*核验依据与时间线/)
  expect(html).not.toMatch(/填入备注|开始调查|重试调查/)
})

it('旧的部分结果仍展示上限与下一步，省略未经核实的推测', () => {
  const html = renderHistory(true)
  expect(html).toMatch(/部分结果.*调查已达请求次数上限。仍需确认来源。.*下一步核查/)
  expect(html).not.toMatch(/自动任务或配置错误|建议处置/)
})
