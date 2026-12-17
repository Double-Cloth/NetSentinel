import { useEffect, useState } from 'react'
import { ApiError, send, type JSONDecoder } from './client'
export { sessionCheck, sessionExpired } from './client'

export interface Page<T> { items: T[]; limit: number; offset: number; has_more: boolean }

export async function requestAPI<T>(path: string, options: RequestInit = {}, csrf?: string, decode?: JSONDecoder): Promise<T> {
  const headers = new Headers(options.headers)
  if (csrf) headers.set('X-CSRF-Token', csrf)
  const { data } = await send<T>(path, { ...options, headers }, 'business', decode)
  if (data === undefined) throw new ApiError('服务响应格式无效，请重试。', 204)
  return data
}

export function jsonRequest(method: string, data: unknown): RequestInit {
  return { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(data) }
}

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) return `${error.message}${error.requestId ? `（请求标识：${error.requestId}）` : ''}`
  return '请求失败，请重试。'
}

interface QueryOptions<T> {
  pollWhen?: (data: T) => boolean
  enabled?: boolean
  decode?: JSONDecoder
  view?: 'summary'
  retainOnRefresh?: boolean
}

export function useAPI<T>(resource: string, { pollWhen, enabled = true, decode, view, retainOnRefresh = !!pollWhen }: QueryOptions<T> = {}) {
  // 表示形式参与请求身份，不写入用户筛选条件或返回地址。
  const path = view ? resource + (resource.includes('?') ? '&' : '?') + 'view=' + view : resource
  const [revision, setRevision] = useState(0)
  const [state, setState] = useState<{ path: string; revision: number; data?: T; error?: string; receivedAt?: number; signal?: AbortSignal }>({ path, revision })
  useEffect(() => {
    if (!enabled) return
    const controller = new AbortController()
    requestAPI<T>(path, { signal: controller.signal }, undefined, decode).then(
      data => { if (!controller.signal.aborted) setState({ path, revision, data, receivedAt: Date.now(), signal: controller.signal }) },
      error => {
        if (controller.signal.aborted) return
        const failed = { path, revision, error: errorMessage(error), signal: controller.signal }
        // 仅临时断网或服务故障保留同一查询的快照，权限变化或资源消失立即清空。
        const transient = error instanceof ApiError && (error.status === 0 || error.status >= 500)
        setState(previous => transient && retainOnRefresh && path === previous.path
          ? { ...failed, data: previous.data, receivedAt: previous.receivedAt } : failed)
      },
    )
    return () => controller.abort()
  }, [path, revision, enabled, decode, retainOnRefresh])
  const current = state.path === path && state.revision === revision && !state.signal?.aborted
  const shouldPoll = enabled && current && !state.error && state.data !== undefined && !!pollWhen?.(state.data)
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
  const refreshing = retainOnRefresh && revision !== state.revision
  const data = enabled && state.path === path && (current || refreshing) ? state.data : undefined
  const failed = enabled && current && state.error
  const lastSuccess = failed && data !== undefined && state.receivedAt !== undefined
    ? ' 当前显示上次成功读取的数据（' + formatTime(state.receivedAt * 1000) + '），请重新加载。' : ''
  return {
    data,
    error: failed ? failed + lastSuccess : undefined,
    loading: enabled && (!current || (state.data === undefined && !state.error)),
    reload: () => setRevision(value => value + 1),
  }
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
  const date = new Date(Math.floor(Number(us) / 1000))
  return Number.isNaN(date.getTime()) ? '' : date.toISOString().slice(0, 19)
}

export function filterParams(form: HTMLFormElement) {
  const params = new URLSearchParams()
  new FormData(form).forEach((value, key) => {
    const text = String(value).trim()
    if (!text) return
    params.set(key, key.endsWith('_us') ? String(new Date(text + 'Z').getTime() * 1000) : text)
  })
  return params
}
