import { afterEach, expect, it, vi } from 'vitest'
import { commit, history, type Exchange, type Proposal } from './conversation'

afterEach(() => vi.unstubAllGlobals())

it('追问只发送最近四轮文本与关联对象，排除幂等键、工具原文和未确认的参数', () => {
  const turn: Exchange = {
    question: '认领这条', answer: '待核对', steps: ['prepare_alert'], key: 'private-key',
    items: [{ kind: 'alert', id: 'a', label: '实际详情' }],
    proposal: { kind: 'alert', id: 'a', action: 'claim', row_version: 3 },
    outcome: { text: '已认领', target: { kind: 'alert', id: 'a' } },
  }
  const turns = history([{ ...turn, question: '不应发送' }, turn, turn, turn, turn])
  expect(turns).toEqual(Array(4).fill({ question: '认领这条', answer: '已认领', targets: [{ kind: 'alert', id: 'a' }] }))
})

it.each<[Proposal, string, object]>([
  [{ kind: 'alert', id: 'a', action: 'claim', row_version: 4 }, '/alerts/a/claim', { row_version: 4 }],
  [{ kind: 'alert', id: 'a', action: 'close', row_version: 5, reason: '已核查' }, '/alerts/a/actions', { row_version: 5, action: 'close', reason: '已核查' }],
  [{ kind: 'alert', id: 'a', action: 'related' }, '/alerts/a/investigations', { goal: 'related' }],
  [{ kind: 'task', id: 'b', action: 'rerun' }, '/tasks/b/rerun', {}],
])('确认时使用原业务接口 %s，断网后重试复用原请求', async (proposal, path, body) => {
  const send = vi.fn().mockRejectedValueOnce(new Error('断网'))
    .mockResolvedValueOnce(new Response(JSON.stringify({ data: { id: 'created' } })))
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
