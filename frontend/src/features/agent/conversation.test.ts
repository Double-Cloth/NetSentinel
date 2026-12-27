import { afterEach, expect, it, vi } from 'vitest'
import { batchSummary, canConfirm, canConfirmBatch, commit, commitBatch, restore, type AlertBatch, type Exchange, type Proposal, type Reply } from './conversation'

afterEach(() => vi.unstubAllGlobals())

it('历史只恢复展示字段，不恢复预览、回执和原幂等键', () => {
  const turn: Exchange = {
    question: '认领这条', answer: '待核对', steps: ['prepare_alert'], key: 'private-key', created_at_us: 12345,
    items: [{ kind: 'alert', id: 'a', label: '实际详情' }],
    proposal: { kind: 'alert', id: 'a', action: 'claim', row_version: 3 },
    batch: { action: 'claim', targets: [{ id: 'a', row_version: 3 }] },
    results: [{ id: 'a', state: 'retry', text: '请求中断' }],
    outcome: { text: '已认领', target: { kind: 'alert', id: 'a' } },
  }
  const [entry] = restore({ id: 'chat', title: '认领这条', updated_at_us: 0, row_version: 1, entries: [turn] })
  expect(entry).toEqual({ question: turn.question, answer: turn.answer, items: turn.items, steps: turn.steps, created_at_us: 12345, key: 'chat-0' })
})

const targets = ['a', 'b', 'c', 'd'].map((id, index) => ({ id, row_version: index + 2 }))
const batch: AlertBatch = { action: 'claim', targets }
const ok = () => new Response(JSON.stringify({ data: { id: 'record' } }))

it('批量确认只允许权限完整、编号不重复且能在卡片核对的告警', () => {
  const info = { model_available: false, unavailable: '', skills: [], tools: [{ name: 'prepare_alert_batch', description: '' }] }
  const permissions = ['alerts.claim', 'alerts.act', 'alerts.read']
  const reply: Reply = { items: targets.map(t => ({ kind: 'alert', id: t.id, label: '可认领' })), answer: '', steps: [], batch }
  expect(canConfirmBatch(reply, permissions, info)).toBe(true)
  expect(canConfirmBatch(reply, permissions.slice(1), info)).toBe(false)
  expect(canConfirmBatch(reply, permissions, { ...info, tools: [] })).toBe(false)
  expect(canConfirmBatch({ ...reply, items: [] }, permissions, info)).toBe(false)
  expect(canConfirmBatch({ ...reply, batch: { ...batch, targets: [...targets, targets[0]] } }, permissions, info)).toBe(false)
  expect(canConfirmBatch({ ...reply, batch: { ...batch, action: 'close' } }, permissions, info)).toBe(false)
})

it('冲突不阻塞其他告警，断网停止后续写入，重试仅重放未收到回执的原请求', async () => {
  const send = vi.fn().mockResolvedValueOnce(ok())
    .mockResolvedValueOnce(new Response(JSON.stringify({ error: { code: 'ALERT_VERSION_CONFLICT' } }), { status: 409 }))
    .mockRejectedValueOnce(new Error('断网')).mockResolvedValueOnce(ok())
  vi.stubGlobal('fetch', send)
  const signal = new AbortController().signal
  const ids = targets.map(t => t.id)
  const initial = await commitBatch(batch, ids, [], 'unique-key', 'csrf', signal)
  expect(initial.map(row => row.state)).toEqual(['done', 'failed', 'retry', 'skipped'])
  expect(initial[1].text).toContain('已更新')
  expect(batchSummary(initial)).toContain('待核对 1 条')
  const retry = await commitBatch(batch, ids, initial, 'unique-key', 'csrf', signal)
  expect(retry.map(row => row.state)).toEqual(['done', 'failed', 'done', 'skipped'])
  expect(send.mock.calls.map(([url]) => url)).toEqual(['a', 'b', 'c', 'c'].map(id => '/api/v1/alerts/' + id + '/claim'))
  expect(send.mock.calls.map(([, init]) => init.headers.get('Idempotency-Key'))).toEqual(['unique-key-0', 'unique-key-1', 'unique-key-2', 'unique-key-2'])
  expect(send.mock.calls.map(([, init]) => JSON.parse(init.body).row_version)).toEqual([2, 3, 4, 4])
})

it.each(['comment', 'close', 'false_positive'] as const)('批量 %s 仅提交勾选的告警和已核对理由，权限变化后停止', async action => {
  const send = vi.fn().mockResolvedValueOnce(new Response('{}', { status: 403 }))
  vi.stubGlobal('fetch', send)
  const res = await commitBatch({ action, reason: '统一说明', targets }, ['b', 'c'], [], 'unique-key', 'csrf', new AbortController().signal)
  expect(res.map(row => [row.id, row.state])).toEqual([['b', 'failed'], ['c', 'skipped']])
  expect(send).toHaveBeenCalledTimes(1)
  const [url, options] = send.mock.calls[0]
  expect(url).toBe('/api/v1/alerts/b/actions')
  expect(JSON.parse(options.body)).toEqual({ action, reason: '统一说明', row_version: 3 })
  expect(options.headers.get('X-CSRF-Token')).toBe('csrf')
})

it('确认按钮同时要求当前账号权限和助手可用工具', () => {
  const preview: Proposal = { kind: 'source', id: 's', action: 'retry', row_version: 1 }
  const info = { model_available: false, unavailable: '', skills: [], tools: [{ name: 'prepare_source_retry', description: '' }] }
  expect(canConfirm(preview, ['sources.read'], info)).toBe(false)
  expect(canConfirm(preview, ['sources.retry'], { ...info, tools: [] })).toBe(false)
  expect(canConfirm(preview, ['sources.retry'], info)).toBe(true)
})

it.each<[Proposal, string, object]>([
  [{ kind: 'alert', id: 'a', action: 'claim', row_version: 4 }, '/alerts/a/claim', { row_version: 4 }],
  [{ kind: 'alert', id: 'a', action: 'close', row_version: 5, reason: '已核查' }, '/alerts/a/actions', { row_version: 5, action: 'close', reason: '已核查' }],
  [{ kind: 'alert', id: 'a', action: 'related' }, '/alerts/a/investigations', { goal: 'related' }],
  [{ kind: 'task', id: 'b', action: 'rerun' }, '/tasks/b/rerun', {}],
  [{ kind: 'source', id: 'c', action: 'retry', row_version: 3 }, '/log-sources/c/retry', { row_version: 3 }],
  [{ kind: 'source', id: 'c', action: 'test', row_version: 2 }, '/log-sources/c/test', { row_version: 2 }],
])('确认时使用原业务接口 %s，断网后重试复用原请求', async (proposal, path, body) => {
  const send = vi.fn().mockRejectedValueOnce(new Error('断网'))
    .mockResolvedValueOnce(new Response(JSON.stringify({ data: proposal.kind === 'source' ? { attempt_id: 'queued' } : { id: 'created' } })))
  vi.stubGlobal('fetch', send)
  const signal = new AbortController().signal
  await expect(commit(proposal, 'retry-key', 'test-csrf', signal)).rejects.toMatchObject({ status: 0 })
  const result = await commit(proposal, 'retry-key', 'test-csrf', signal)
  expect(result.target.id).toBe(proposal.action === 'rerun' ? 'created' : proposal.id)
  for (const [url, options] of send.mock.calls) {
    expect(url).toBe('/api/v1' + path)
    expect(options.method).toBe('POST')
    expect(JSON.parse(options.body)).toEqual(body)
    expect(options.headers.get('Idempotency-Key')).toBe('retry-key')
    expect(options.headers.get('X-CSRF-Token')).toBe('test-csrf')
  }
})

it('拒绝将不匹配的动作发往其他业务对象', async () => {
  const send = vi.fn()
  vi.stubGlobal('fetch', send)
  await expect(commit({ kind: 'task', id: 'a', action: 'claim' }, 'retry-key', 'test-csrf', new AbortController().signal)).rejects.toThrow()
  expect(send).not.toHaveBeenCalled()
})

it('收到缺失任务编号的响应时不显示已成功提交', async () => {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ data: {} }))))
  await expect(commit({ kind: 'task', id: 'a', action: 'rerun' }, 'retry-key', 'test-csrf', new AbortController().signal))
    .rejects.toMatchObject({ status: 0 })
})
