import { ApiError, send } from './client'

async function registrationRequest<T>(path: string, options: RequestInit = {}): Promise<T> {
  const { data, status } = await send<T>('/auth/' + path, options, 'auth')
  if (!data) throw new ApiError('服务响应格式无效，请重试。', status)
  return data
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
