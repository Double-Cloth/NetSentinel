import { afterEach, expect, it, vi } from 'vitest'
import { accountHeader, bindAccount, savedAccount, send } from './client'
import { browserAccounts, requestSession, selectAccount, validPassword } from './session'
import { requestRegistration } from './registration'

afterEach(() => {
  bindAccount('')
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('拒绝不完整会话，认证失败不触发业务过期事件', async () => {
  const dispatchEvent = vi.fn()
  vi.stubGlobal('window', { dispatchEvent })
  vi.stubGlobal('fetch', vi.fn()
    .mockResolvedValueOnce(Response.json({ data: { user: { id: '1', username: 'demo', role: 'admin' }, csrf_token: 'test' } }))
    .mockResolvedValueOnce(Response.json({ error: { message: '用户名或密码错误' } }, { status: 401 }))
    .mockResolvedValueOnce(new Response(null, { status: 204 })))
  await expect(requestSession('me', {})).rejects.toMatchObject({ message: '服务响应格式无效，请重试。' })
  await expect(requestSession('login', {})).rejects.toMatchObject({ status: 401, message: '用户名或密码错误' })
  expect(dispatchEvent).not.toHaveBeenCalled()
  await expect(requestSession('logout', {})).resolves.toBeUndefined()
})

it.each(['会话', '注册'])('%s请求超时后允许重试', async phase => {
  const deadline = new AbortController()
  vi.spyOn(AbortSignal, 'timeout').mockReturnValue(deadline.signal)
  vi.stubGlobal('fetch', vi.fn((_url, { signal }: RequestInit) => new Promise((_resolve, reject) => {
    signal?.addEventListener('abort', () => reject(signal.reason))
  })))
  const result = phase === '会话' ? requestSession('me', {}) : requestRegistration('visitor', 'synthetic-password', 'analyst')
  deadline.abort(new DOMException('timeout', 'TimeoutError'))
  await expect(result).rejects.toMatchObject({ status: 0, message: '请求超时，请重试。' })
})

it('注册与账号维护按字符数和 UTF-8 字节数校验密码', () => {
  expect(validPassword('甲'.repeat(24))).toBe(true)
  expect(validPassword('甲'.repeat(25))).toBe(false)
  expect(validPassword('甲'.repeat(11))).toBe(false)
})

it('标签页只保存账号 ID，切换期间上一账号的迟到响应不会使新账号退出', async () => {
  const storage = new Map<string, string>()
  vi.stubGlobal('sessionStorage', { getItem: (key: string) => storage.get(key), setItem: (key: string, value: string) => storage.set(key, value) })
  const dispatchEvent = vi.fn()
  vi.stubGlobal('window', { dispatchEvent })
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({}, { status: 401 })).mockResolvedValueOnce(Response.json({ data: ['ok'] }))
  vi.stubGlobal('fetch', fetch)
  bindAccount('first')
  const pending = send('/alerts', {}, 'business')
  bindAccount('second')
  await expect(pending).rejects.toMatchObject({ name: 'AbortError' })
  expect(dispatchEvent).not.toHaveBeenCalled()
  await send('/alerts', {}, 'business')
  expect(fetch.mock.calls.map(([, options]) => options.headers.get(accountHeader))).toEqual(['first', 'second'])
  expect(savedAccount()).toBe('second')
  expect([...storage.values()]).toEqual(['second'])
})

it('标签页存储不可写时仍区分已退出与从未选择，旧存储不能覆盖当前账号', () => {
  vi.stubGlobal('sessionStorage', { getItem: () => 'old', setItem: () => { throw new Error('只读') } })
  bindAccount('reader')
  expect(savedAccount()).toBe('reader')
  bindAccount('')
  expect(savedAccount()).toBe('')
})

it.each([200, 401])('同一账号重新登录后丢弃旧会话的迟到响应（%i）', async status => {
  const dispatchEvent = vi.fn()
  vi.stubGlobal('window', { dispatchEvent })
  vi.stubGlobal('fetch', vi.fn()
    .mockResolvedValueOnce(Response.json({ data: ['旧会话'] }, { status }))
    .mockResolvedValueOnce(Response.json({ data: ['新会话'] })))
  bindAccount('reader')
  const old = send('/alerts', {}, 'business')
  bindAccount('reader')
  await expect(old).rejects.toMatchObject({ name: 'AbortError' })
  expect(dispatchEvent).not.toHaveBeenCalled()
  await expect(send('/alerts', {}, 'business')).resolves.toMatchObject({ data: ['新会话'] })
})

it('没有有效账号时允许登录，账号清单不完整和切换身份不符时拒绝进入', async () => {
  const signal = new AbortController().signal
  const user = { id: 'reader', username: 'reader', role: 'auditor' }
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({}, { status: 401 }))
    .mockResolvedValueOnce(Response.json({ data: [{ id: 'only' }] }))
    .mockResolvedValueOnce(Response.json({ data: [user] }))
    .mockResolvedValueOnce(Response.json({ data: { user, permissions: [], csrf_token: 'fixture' } }))
  vi.stubGlobal('fetch', fetch)
  await expect(browserAccounts(signal)).resolves.toEqual([])
  await expect(browserAccounts(signal)).rejects.toMatchObject({ message: '账号列表格式无效，请重试。' })
  await expect(browserAccounts(signal)).resolves.toEqual([user])
  await expect(selectAccount('another')).rejects.toMatchObject({ status: 401 })
  expect(new Headers(fetch.mock.calls[3][1].headers).get(accountHeader)).toBe('another')
})
