import { ApiError, send } from './client'

export interface Session {
  user: { id: string; username: string; role: 'admin' | 'analyst' | 'auditor' }
  permissions: string[]
  csrf_token: string
}

export function requestSession(action: 'login' | 'me', options: RequestInit): Promise<Session>
export function requestSession(action: 'logout', options: RequestInit): Promise<void>
export async function requestSession(action: 'login' | 'me' | 'logout', options: RequestInit): Promise<Session | void> {
  const { data: session, status, requestId } = await send<Session>('/auth/' + action, options, 'auth')
  if (action === 'logout' && status === 204) return
  const user = session?.user
  if (action === 'logout' || !user?.id || !user.username || !['admin', 'analyst', 'auditor'].includes(user.role) ||
      !session?.csrf_token || !Array.isArray(session.permissions) || !session.permissions.every(value => typeof value === 'string')) {
    throw new ApiError('服务响应格式无效，请重试。', status, requestId)
  }
  return session
}

export const roleNames: Record<Session['user']['role'], string> = { admin: '管理员', analyst: '安全分析员', auditor: '审计者' }

export function validPassword(value: string) {
  return [...value].length >= 12 && new TextEncoder().encode(value).length <= 72
}
