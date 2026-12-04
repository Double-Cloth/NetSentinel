import { afterEach, describe, expect, it, vi } from 'vitest'
import { requestRegistration } from './registration'

afterEach(() => vi.unstubAllGlobals())

describe('访客注册申请', () => {
  it('先取得令牌，再用同源 Cookie 与 CSRF 提交申请', async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: { csrf_token: 'synthetic-token' } })))
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: { status: 'pending' } }), { status: 202 }))
    vi.stubGlobal('fetch', fetch)
    await expect(requestRegistration('visitor', 'synthetic-password', 'auditor')).resolves.toBe('pending')
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(fetch.mock.calls[0][0]).toBe('/api/v1/auth/registration-token')
    expect(fetch.mock.calls[1][0]).toBe('/api/v1/auth/register')
    expect(fetch.mock.calls[1][1]).toMatchObject({ credentials: 'same-origin', method: 'POST' })
    expect(fetch.mock.calls[1][1].headers['X-CSRF-Token']).toBe('synthetic-token')
    expect(JSON.parse(fetch.mock.calls[1][1].body)).toEqual({ username: 'visitor', password: 'synthetic-password', role: 'auditor' })
  })

  it('审核关闭时识别立即启用的安全分析员', async () => {
    const fetch = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: { csrf_token: 'synthetic-token' } })))
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: { status: 'active' } }), { status: 201 }))
    vi.stubGlobal('fetch', fetch)
    await expect(requestRegistration('visitor', 'synthetic-password', 'analyst')).resolves.toBe('active')
    expect(JSON.parse(fetch.mock.calls[1][1].body).role).toBe('analyst')
  })

  it('保留服务错误并拒绝虚假成功响应', async () => {
    vi.stubGlobal('fetch', vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: { csrf_token: 'synthetic-token' } })))
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: { message: '用户名已被使用' }, request_id: 'request' }), { status: 409 })))
    await expect(requestRegistration('visitor', 'synthetic-password', 'auditor')).rejects.toMatchObject({ status: 409, message: '用户名已被使用', requestId: 'request' })
    vi.stubGlobal('fetch', vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: { csrf_token: 'synthetic-token' } })))
      .mockResolvedValueOnce(new Response(JSON.stringify({ data: { status: 'enabled' } }))))
    await expect(requestRegistration('visitor', 'synthetic-password', 'auditor')).rejects.toMatchObject({ message: '服务响应格式无效，请重试。' })
  })
})
