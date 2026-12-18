import { afterEach, expect, it, vi } from 'vitest'
import { requestSession, validPassword } from './session'
import { requestRegistration } from './registration'

afterEach(() => {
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
