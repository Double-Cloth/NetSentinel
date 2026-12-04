import { ApiError } from './client'

async function registrationRequest<T>(path: string, options: RequestInit = {}): Promise<T> {
  let response: Response
  try {
    response = await fetch(`/api/v1/auth/${path}`, { ...options, credentials: 'same-origin', headers: { Accept: 'application/json', ...options.headers } })
  } catch {
    throw new ApiError('无法连接服务，请重试。', 0)
  }
  const body = await response.json().catch(() => null) as { data?: T; error?: { message?: string }; request_id?: string } | null
  if (!response.ok) throw new ApiError(body?.error?.message ?? '申请失败，请重试。', response.status, body?.request_id)
  if (!body?.data) throw new ApiError('服务响应格式无效，请重试。', response.status, body?.request_id)
  return body.data
}

export type RegistrationRole = 'auditor' | 'analyst'
export type RegistrationStatus = 'pending' | 'active'

export async function requestRegistration(username: string, password: string, role: RegistrationRole): Promise<RegistrationStatus> {
  const token = await registrationRequest<{ csrf_token: string }>('registration-token')
  if (!token.csrf_token) throw new ApiError('注册验证不可用，请重试。', 0)
  const result = await registrationRequest<{ status: string }>('register', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': token.csrf_token },
    body: JSON.stringify({ username, password, role }),
  })
  if (result.status !== 'pending' && result.status !== 'active') throw new ApiError('服务响应格式无效，请重试。', 0)
  return result.status
}
