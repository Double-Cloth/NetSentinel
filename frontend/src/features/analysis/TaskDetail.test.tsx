import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { draftTemplate } from './ruleSpec'
import { TaskDetail } from './TaskDetail'
import type { Task } from './types'

afterEach(() => vi.restoreAllMocks())

const rule = {
  version: 2, spec_hash: 'sample', engine_semantics_version: '1',
  spec: { ...draftTemplate('count'), name: '连续认证失败', rule_id: 'R-001' },
}
const snapshot = { dataset_id: 'd1', dataset_digest: 'sample', parser_version: '1', engine_build: '1', rule }
const task: Task = {
  id: 't1', dataset_id: 'd1', source_host: 'lab-gateway', origin: 'manual', snapshot, snapshot_hash: 'sample',
  created_at_us: 200, first_event_us: 0, last_event_us: 120, total_events: 9, processed_events: 9,
  status: 'succeeded', phase: 'completed', new_alerts: 0, reused_alerts: 0, stats: {},
}

function render(changes: Partial<Task>, permissions: string[] = []) {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/tasks/t1' ? { ...task, ...changes } : { batch: { source_id: 'src' } },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  return renderToStaticMarkup(<TaskDetail id="t1" go={vi.fn()} onNavigate={vi.fn()}
    session={{ user: { id: 'u', username: 'reader', role: permissions.length ? 'analyst' : 'auditor' }, permissions, csrf_token: '' }} />)
}

it('单规则快照保留来源、版本、微秒、触发说明与无告警结论，审计者无写入口', () => {
  const html = render({})
  expect(html).toMatch(/分析成功.*已检查 1 条规则，本次没有关联告警。.*lab-gateway.*手动复核/)
  expect(html).toContain('00:00:00.000120')
  expect(html).toContain('href="/rules/R-001/versions/2"')
  expect(html).toContain('5 分钟内，「SSH 登录失败」达到 5 次')
  expect(html).toContain('href="/sources/src"')
  expect(html).not.toMatch(/重跑原快照|0.00 ms|已安全/)
})

it('多规则重跑分别展示新增、复用和冻结版本的描述', () => {
  const second = { ...rule, version: 3, spec: { ...rule.spec, rule_id: 'R-002', name: '另一规则', description: '快照中的说明' } }
  const html = render({ origin: 'rerun', new_alerts: 1, reused_alerts: 2, stats: { engine_elapsed_ns: 1500000 },
    snapshot: { ...snapshot, rule: undefined, rules: [rule, second], source_scope: { source_id: 'src' } } }, ['tasks.rerun'])
  expect(html).toContain('已检查 2 条规则，新增 1 条告警，复用 2 条已有告警')
  expect(html).toContain('href="/rules/R-002/versions/3"')
  expect(html).toContain('快照中的说明')
  expect(html).toContain('href="/alerts?task_id=t1"')
  expect(html).toContain('按回放范围统计')
  expect(html).toContain('1.50')
  expect(html).toContain('重跑原快照')
})

it.each([['queued', '排队中'], ['running', '运行中'], ['committing', '正在发布']])('%s 时不提前展示正式结果或重跑', (status, label) => {
  const html = render({ status, phase: 'detecting', processed_events: 5 }, ['tasks.rerun'])
  expect(html).toContain(label)
  expect(html).not.toMatch(/重跑原快照|本次没有关联告警|查看本任务告警|分析成功/)
})

it('损坏的快照不可重跑，仍保留输入和故障说明', () => {
  const html = render({ status: 'failed', phase: 'reading', error_code: 'INPUT_SNAPSHOT_INVALID', snapshot: undefined }, ['tasks.rerun'])
  expect(html).toContain('查看输入与原文')
  expect(html).toContain('快照校验失败')
  expect(html).not.toContain('重跑原快照')
})

it('失败时标明阶段、恢复建议和未发布状态', () => {
  const html = render({ status: 'failed', phase: 'reading', error_code: 'ENGINE_INPUT_FAILED' }, ['tasks.rerun'])
  expect(html).toMatch(/分析失败.*读取日志阶段未完成，本次结果未发布。.*日志读取失败，请检查数据集。/)
  expect(html).toContain('重跑原快照')
  expect(html).not.toContain('查看本任务告警')
})
