export interface Health {
  status: 'ok' | 'unavailable'
  checks: Record<'api' | 'database' | 'directory', 'ready' | 'unavailable'>
  engine_semantics_version: string
}

export class ApiError extends Error {
  constructor(message: string, public readonly status: number, public readonly requestId?: string, public readonly details?: { path: string; message: string }[], public readonly code?: string, public readonly retryAt?: number) {
    super(message)
    this.name = 'ApiError'
  }
}

export const sessionExpired = 'netsentinel:session-expired'
export const sessionCheck = 'netsentinel:session-check'
export const accountHeader = 'X-NetSentinel-Account'
// null 表示本页尚未选过账号，空串表示已退出，不能自动切到另一个身份。
let account: string | null = null
let requests = new AbortController()
let generation = 0

export function bindAccount(id: string) {
  // 同一账号在其他标签页重新登录也会轮换 Cookie。旧响应不得影响新会话。
  requests.abort()
  requests = new AbortController()
  account = id
  // 浏览器禁用存储时仍可在当前页面切换。会话凭证始终由 HttpOnly Cookie 管理。
  try { sessionStorage.setItem(accountHeader, id) } catch { /* 仅在内存中保留 */ }
  return ++generation
}

export function savedAccount() {
  if (account !== null) return account
  try { return sessionStorage.getItem(accountHeader) } catch { return null }
}

export type JSONDecoder = (source: string) => unknown
export const exactJSON = JSON as JSON & { rawJSON?: (source: string) => object; isRawJSON?: (value: unknown) => boolean }

export function decodeExactJSON(source: string): unknown {
  // 事件时间、规则谓词和 Finding 去重值均支持 int64，显示和重新编码时保留原始字面量。
  return JSON.parse(source, (_key, value: unknown, context?: { source?: string }) => {
    if (typeof value !== 'number' || !Number.isInteger(value) || Number.isSafeInteger(value)) return value
    if (!context?.source || !exactJSON.rawJSON) throw new ApiError('当前浏览器无法精确读取结果中的大整数，请使用新版浏览器。', 200)
    return exactJSON.rawJSON(context.source)
  })
}

const requestTimeoutMS = 30_000

// 只保存限流截止时间，不存请求正文、凭据或响应。不同方法、资源之间互不阻塞。
const cooldowns = new Map<string, number>()

export function retryDeadline(value: string | null, now: number) {
  if (!value) return
  const deadline = /^\d+$/.test(value) ? now + Number(value) * 1000 : Date.parse(value)
  return Number.isSafeInteger(deadline) && deadline > now ? deadline : undefined
}

function waitMessage(deadline: number) {
  return '请在 ' + Math.max(1, Math.ceil((deadline - Date.now()) / 1000)) + ' 秒后重试。'
}

// 业务接口的 401 才触发重新登录，认证错误由入口表单呈现。
export async function send<T>(path: string, options: RequestInit, kind: 'business' | 'auth' | 'health', decode?: JSONDecoder) {
  options.signal?.throwIfAborted()
  const key = (kind === 'business' ? account ?? '' : '') + ' ' + (options.method ?? 'GET') + ' ' + path.split('?')[0]
  const until = cooldowns.get(key)
  if (until && until > Date.now()) throw new ApiError(waitMessage(until), 429, undefined, undefined, undefined, until)
  if (until) cooldowns.delete(key)
  const headers = kind === 'business' || options.headers instanceof Headers || Array.isArray(options.headers)
    ? new Headers(options.headers) : { ...options.headers, Accept: 'application/json' }
  if (headers instanceof Headers) headers.set('Accept', 'application/json')
  if (kind === 'business' && headers instanceof Headers && account) headers.set(accountHeader, account)
  const deadline = AbortSignal.timeout(kind === 'health' ? 6000 : requestTimeoutMS)
  const retry = options.method && options.method !== 'GET' && kind === 'business' ? '请先核对操作结果，再决定是否重试。' : '请重试。'
  const signals = [deadline]
  if (options.signal) signals.push(options.signal)
  if (kind === 'business') signals.push(requests.signal)
  const signal = AbortSignal.any(signals)
  function throwIfAborted() {
    if (!signal.aborted) return
    if (deadline.aborted && signal.reason === deadline.reason) {
      throw new ApiError(kind === 'health' ? '服务检查超时，请重新检查。' : '请求超时，' + retry, 0)
    }
    throw signal.reason
  }
  let response: Response
  try {
    response = await fetch(`/api/v1${path}`, { ...options, headers, credentials: 'same-origin', signal })
  } catch {
    throwIfAborted()
    if (kind === 'health') throw new ApiError('无法连接服务，请确认后端已启动后重试。', 0)
    throw new ApiError(!options.method || options.method === 'GET' ? '无法连接服务，请重试。' : '无法连接服务，' + retry, 0)
  }
  throwIfAborted()
  if (kind === 'business' && response.status === 401) window.dispatchEvent(new Event(sessionExpired))
  const status = response.status
  if (status === 204 && kind === 'auth' && path === '/auth/logout') return { status, data: undefined }
  const payload = decode && response.ok ? response.text().then(decode) : response.json()
  const body = await payload.catch((failure: unknown) => {
    throwIfAborted()
    if (failure instanceof ApiError) throw failure
    // 收到成功响应头后连接仍可能中断。保留同一查询的上次快照，写操作提示先核实结果。
    if (response.ok && failure instanceof TypeError) {
      throw new ApiError('响应传输中断，' + retry, 0, response.headers.get('X-Request-ID') ?? undefined)
    }
    return null
  }) as { data?: T; error?: { code?: string; message?: string; details?: { path: string; message: string }[] }; request_id?: string } | null
  throwIfAborted()
  const invalid = kind === 'health' ? '服务响应格式无效，请重新检查。' : '服务响应格式无效，请重试。'
  if (kind === 'health' && (!body || typeof body !== 'object')) throw new ApiError(invalid, status)
  if (!response.ok && !(kind === 'health' && status === 503)) {
    const retryAt = status === 429 ? retryDeadline(response.headers.get('Retry-After'), Date.now()) : undefined
    if (retryAt) {
      for (const [resource, end] of cooldowns) if (end <= Date.now()) cooldowns.delete(resource)
      cooldowns.set(key, Math.max(cooldowns.get(key) ?? 0, retryAt))
    }
    const message = body?.error?.message
    const reason = typeof message === 'string' && message ? message : '请求失败（HTTP ' + status + '）'
    const requestId = body?.request_id || response.headers.get('X-Request-ID') || undefined
    throw new ApiError(retryAt ? reason + '。' + waitMessage(retryAt) : reason, status, requestId, body?.error?.details, body?.error?.code, retryAt)
  }
  if (body?.data == null) throw new ApiError(invalid, status, body?.request_id)
  return { status, data: body.data, requestId: body.request_id }
}

export async function fetchHealth(signal: AbortSignal): Promise<Health> {
  const { data: health, status, requestId } = await send<Partial<Health>>('/health/ready', { signal }, 'health')
  if (!health || !['ok', 'unavailable'].includes(health.status ?? '') ||
      typeof health.engine_semantics_version !== 'string' ||
      !['api', 'database', 'directory'].every(key => ['ready', 'unavailable'].includes(health.checks?.[key as keyof Health['checks']] ?? ''))) {
    throw new ApiError('服务响应格式无效，请重新检查。', status, requestId)
  }
  return health as Health
}
