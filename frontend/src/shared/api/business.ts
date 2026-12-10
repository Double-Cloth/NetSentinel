import { useEffect, useState } from 'react'
import { ApiError } from './client'

export interface Page<T> { items: T[]; limit: number; offset: number; has_more: boolean }

export const sessionExpired = 'netsentinel:session-expired'
export const sessionCheck = 'netsentinel:session-check'

type JSONDecoder = (source: string) => unknown
const requestTimeoutMS = 30_000

export async function requestAPI<T>(path: string, options: RequestInit = {}, csrf?: string, decode?: JSONDecoder): Promise<T> {
  const headers = new Headers(options.headers)
  headers.set('Accept', 'application/json')
  if (csrf) headers.set('X-CSRF-Token', csrf)
  const deadline = AbortSignal.timeout(requestTimeoutMS)
  const signal = options.signal ? AbortSignal.any([options.signal, deadline]) : deadline
  function throwIfAborted() {
    if (!signal.aborted) return
    if (deadline.aborted && signal.reason === deadline.reason) {
      throw new ApiError('请求超时，请重试。已填写内容仍保留。', 0)
    }
    throw signal.reason
  }
  let response: Response
  try {
    response = await fetch(`/api/v1${path}`, { ...options, headers, credentials: 'same-origin', signal })
  } catch {
    throwIfAborted()
    throw new ApiError('无法连接服务，请重试。已填写内容仍保留。', 0)
  }
  if (response.status === 401) window.dispatchEvent(new Event(sessionExpired))
  const payload = decode && response.ok ? response.text().then(decode) : response.json()
  const body = await payload.catch((failure: unknown) => {
    throwIfAborted()
    if (failure instanceof ApiError) throw failure
    return null
  }) as { data?: T; error?: { message?: string; details?: { path: string; message: string }[] }; request_id?: string } | null
  if (!response.ok) throw new ApiError(body?.error?.message ?? '请求失败，请重试。', response.status, body?.request_id, body?.error?.details)
  if (!body || body.data === undefined || body.data === null) throw new ApiError('服务响应格式无效，请重试。', response.status, body?.request_id)
  return body.data
}

export function jsonRequest(method: string, data: unknown): RequestInit {
  return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) }
}

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) return `${error.message}${error.requestId ? `（请求标识：${error.requestId}）` : ''}`
  return '请求失败，请重试。'
}

export function useAPI<T>(path: string, pollWhen?: (data: T) => boolean, enabled = true, decode?: JSONDecoder) {
  const [revision, setRevision] = useState(0)
  const [state, setState] = useState<{ path: string; revision: number; data?: T; error?: string; signal?: AbortSignal }>({ path, revision })
  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    requestAPI<T>(path, { signal: controller.signal }, undefined, decode).then(
      data => { if (!controller.signal.aborted) setState({ path, revision, data, signal: controller.signal }) },
      error => { if (!controller.signal.aborted) setState({ path, revision, error: errorMessage(error) }) },
    )
    return () => controller.abort()
  }, [path, revision, enabled, decode])
  const current = state.path === path && state.revision === revision
  const shouldPoll = enabled && current && state.data !== undefined && !!pollWhen?.(state.data)
  useEffect(() => {
    if (!shouldPoll || state.signal?.aborted) return
    let timer: number | undefined
    function schedule() {
      window.clearTimeout(timer)
      if (!document.hidden) timer = window.setTimeout(() => setRevision(value => value + 1), 2000)
    }
    schedule()
    document.addEventListener('visibilitychange', schedule)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', schedule)
    }
  }, [shouldPoll, state.signal, decode])
  return { data: state.path === path && (current || pollWhen) ? state.data : undefined, error: current ? state.error : undefined,
    loading: !current || (!state.data && !state.error), reload: () => setRevision(value => value + 1) }
}

export function formatTime(us: number | { readonly rawJSON: string }) {
  // 精确 JSON 解码器会保留大整数原文。先换算为毫秒，避免边界日期被舍入到下一天。
  let ms: number
  if (typeof us === 'number') {
    ms = Math.floor(us / 1000)
  } else {
    const micros = BigInt(us.rawJSON)
    ms = Number((micros < 0n ? micros - 999n : micros) / 1000n)
  }
  return new Date(ms).toISOString().replace('T', ' ').replace('Z', ' UTC')
}

export function datetimeValue(us: string | null) {
  if (!us || !Number.isFinite(Number(us))) return ''
  const date = new Date(Number(us) / 1000)
  return Number.isNaN(date.getTime()) ? '' : date.toISOString().slice(0, 19)
}

export function filterParams(form: HTMLFormElement) {
  const params = new URLSearchParams()
  new FormData(form).forEach((value, key) => {
    if (!String(value)) return
    params.set(key, key.endsWith('_us') ? String(new Date(`${value}Z`).getTime() * 1000) : String(value))
  })
  return params
}
