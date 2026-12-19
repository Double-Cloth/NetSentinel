import { accountHeader, ApiError, send } from './client'

export interface Session {
  user: { id: string; username: string; role: 'admin' | 'analyst' | 'auditor' }
  permissions: string[]
  csrf_token: string
}

function validUser(user: Session['user']) {
  return typeof user?.id === 'string' && /^[\w-]+$/.test(user.id) &&
    typeof user.username === 'string' && !!user.username && ['admin', 'analyst', 'auditor'].includes(user.role)
}

export async function browserAccounts(signal: AbortSignal) {
  try {
    const { data, status, requestId } = await send<Session['user'][]>('/auth/accounts', { signal }, 'auth')
    if (!Array.isArray(data) || !data.every(validUser)) throw new ApiError('账号列表格式无效，请重试。', status, requestId)
    return data
  } catch (failure) {
    if (failure instanceof ApiError && failure.status === 401) return []
    throw failure
  }
}

export async function selectAccount(id: string, signal?: AbortSignal) {
  const session = await requestSession('me', { headers: { [accountHeader]: id }, signal })
  if (session.user.id !== id) throw new ApiError('账号不匹配，请重新登录。', 401)
  return session
}

export function requestSession(action: 'login' | 'me', options: RequestInit): Promise<Session>
export function requestSession(action: 'logout', options: RequestInit): Promise<void>
export async function requestSession(action: 'login' | 'me' | 'logout', options: RequestInit): Promise<Session | void> {
  const { data: session, status, requestId } = await send<Session>('/auth/' + action, options, 'auth')
  if (action === 'logout' && status === 204) return
  const user = session?.user
  if (action === 'logout' || !user || !validUser(user) ||
      !session?.csrf_token || !Array.isArray(session.permissions) || !session.permissions.every(value => typeof value === 'string')) {
    throw new ApiError('服务响应格式无效，请重试。', status, requestId)
  }
  return session
}

export const roleNames: Record<Session['user']['role'], string> = { admin: '管理员', analyst: '安全分析员', auditor: '审计者' }

export const roleSummary: Record<Session['user']['role'], string> = {
  admin: '管理账号、采集、规则与通知，可转派告警、删除记录和清除全部日志。',
  analyst: '认领告警，核对证据，仅处置本人负责的告警。可校验和试跑规则、手动复核、重跑已结束任务。',
  auditor: '只读访问。核对日志原文、规则版本与告警证据，追溯处置和投递记录。不能修改配置或处置告警。',
}

export function validPassword(value: string) {
  return [...value].length >= 12 && new TextEncoder().encode(value).length <= 72
}
