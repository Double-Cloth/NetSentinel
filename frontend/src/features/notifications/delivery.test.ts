import { afterEach, expect, it, vi } from 'vitest'
import { deliveryCommand, isActive, type Delivery } from './delivery'

afterEach(() => { vi.unstubAllGlobals() })

it('仅排队、发送和等待重试继续轮询', () => {
  const states: Delivery['status'][] = ['pending', 'sending', 'retry_wait', 'sent', 'dead']
  expect(states.map(status => isActive({ status } as Delivery))).toEqual([true, true, true, false, false])
})

it('测试消息断网后复用相同请求键，受理后下一次提交使用新键', async () => {
  const fetch = vi.fn().mockRejectedValueOnce(new Error('offline'))
    .mockImplementation(async () => Response.json({ data: { id: 'sample', status: 'pending' } }, { status: 202 }))
  vi.stubGlobal('fetch', fetch)
  const command = deliveryCommand()
  const send = () => command('/notifications/test', { revision: 2 }, 'csrf')
  await expect(send()).rejects.toMatchObject({ status: 0 })
  await expect(send()).resolves.toMatchObject({ status: 'pending' })
  await send()
  const [a, b, c] = fetch.mock.calls.map(([, options]) => options.headers.get('Idempotency-Key'))
  expect(a).toMatch(/^[A-Za-z0-9_-]{8,128}$/)
  expect(a).toBe(b)
  expect(a).not.toBe(c)
  expect(fetch.mock.calls[0][1].headers.get('X-CSRF-Token')).toBe('csrf')
})

it('重投保留并发冲突，改变原因或版本后使用新键', async () => {
  const fetch = vi.fn(async (_url: string, _options: RequestInit) => Response.json({ error: { message: '状态已变化' } }, { status: 409 }))
  vi.stubGlobal('fetch', fetch)
  const command = deliveryCommand()
  for (const [row_version, reason] of [[1, 'remote_recovered'], [1, 'operator_recheck'], [3, 'operator_recheck']] as const) {
    await expect(command('/notifications/deliveries/example/retry', { row_version, reason }, 'csrf')).rejects.toMatchObject({ status: 409 })
  }
  expect(new Set(fetch.mock.calls.map(([, options]) => new Headers(options.headers).get('Idempotency-Key'))).size).toBe(3)
  expect(JSON.parse(String(fetch.mock.calls[2][1].body))).toEqual({ row_version: 3, reason: 'operator_recheck' })
})
