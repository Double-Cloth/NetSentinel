import { diagnostic } from './diagnostics'
import { useEffect, useEffectEvent, useState } from 'react'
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

export function jsonRequest(method: string, data: unknown, key?: string): RequestInit {
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (key) headers['Idempotency-Key'] = key
  return { method, headers, body: JSON.stringify(data) }
}

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    const hints: Record<string, string> = {
      ORIGIN_DENIED: '请核对访问地址和部署来源。',
      CSRF_INVALID: '请刷新页面以更新会话验证信息。',
      PERMISSION_DENIED: '当前账号没有执行此操作的权限，请联系管理员。',
      VERSION_CONFLICT: '这条记录已发生变化，请刷新并核对最新内容后再提交。',
      ALERT_VERSION_CONFLICT: '告警已更新，请刷新后核对负责人。',
      ALERT_STATE_CONFLICT: '当前状态下无法执行此操作，请核对最新处置记录。',
      IDEMPOTENCY_CONFLICT: '请核对上次操作结果。',
      RAW_INTEGRITY_FAILED: '原文校验未通过，请联系管理员核对文件和行摘要。',
      SOURCE_BUSY: '请等待当前采集结束。',
      NOTIFICATION_DISABLED: '请先确认通知配置已启用。',
    }
    const code = error.code ?? ''
    if (code === 'RULE_SCHEMA_INVALID' && error.message.includes('规则身份')) return '请填写规则编号和名称，并保留模板的格式版本。'
    if (code === 'RULE_FIELD_UNKNOWN') return '所选日志没有这个字段，或字段不适合当前条件。请核对日志类型和字段名称。'
    if (code === 'RULE_VALUE_TYPE') return '比较值的类型不正确，请检查该字段需要的是数字、文字还是是否选项。'
    if (code === 'RULE_TYPE_UNSUPPORTED') return '请选择按次数、不同值或事件顺序检测。'
    if (code === 'CONFIG_INVALID') {
      const fields: Record<string, string> = { '/source_host': '来源主机名', '/year': '日志年份', '/timezone': '日志时区', '/format': '日志格式' }
      return '请检查' + (fields[error.details?.[0]?.path ?? ''] ?? '日志格式和解析设置') + '后再提交。'
    }
    if (['INPUT_TOO_LARGE', 'LINE_LIMIT_EXCEEDED', 'ENCODING_INVALID'].includes(code)) return diagnostic(code)
    if (error.status === 429) return error.message
    if (code === 'VERSION_CONFLICT' && error.message.includes('主机设置')) return error.message
    if (Object.hasOwn(hints, code)) return hints[code]
    if (error.status === 403) return '当前账号没有执行此操作的权限，请联系管理员。'
    if (/^请求失败（HTTP/.test(error.message)) return '服务暂时无法处理请求，请稍后重试。'
    return error.message
  }
  return '请求失败，请重试。'
}

export function transientFailure(error: unknown) {
  return error instanceof ApiError && [0, 408, 429, 500, 502, 503, 504].includes(error.status)
}

interface QueryOptions<T> {
  load?: (signal: AbortSignal) => Promise<T>
  pollWhen?: (data: T) => boolean
  enabled?: boolean
  decode?: JSONDecoder
  view?: 'summary'
  refreshAfterPurge?: boolean
}

const purgeChannel = 'netsentinel:logs-purged'

export function useLogPurge(enabled: boolean, reset: () => void) {
  const onPurge = useEffectEvent(reset)
  useEffect(() => {
    if (!enabled || typeof BroadcastChannel === 'undefined') return
    const channel = new BroadcastChannel(purgeChannel)
    channel.onmessage = () => onPurge()
    return () => channel.close()
  }, [enabled])
}

export function notifyLogPurge() {
  if (typeof BroadcastChannel === 'undefined') return
  const channel = new BroadcastChannel(purgeChannel)
  channel.postMessage('purged')
  channel.close()
}

export const dataChanged = 'netsentinel:data-changed'

// 一个工作台共用一个长轮询。只通知查询重新读取，不跨账号传递业务数据。
export function watchChanges(reportFailure: (failed: boolean) => void) {
  let timer: number | undefined
  let controller: AbortController | undefined
  let revision = ''
  function refresh() {
    window.dispatchEvent(new Event(dataChanged))
  }
  async function wait(signal: AbortSignal) {
    let delay = 0
    try {
      const path = '/changes' + (revision ? '?since=' + encodeURIComponent(revision) : '')
      const next = await requestAPI<{ revision: string }>(path, { signal })
      if (signal.aborted) return
      if (typeof next.revision !== 'string' || !next.revision || next.revision.length > 64) throw new Error('变更标识无效')
      reportFailure(false)
      // 首次握手也复查，避免漏掉页面首次读取到订阅建立之间的提交。
      if (next.revision !== revision) refresh()
      revision = next.revision
    } catch (failure) {
      if (signal.aborted || (failure instanceof DOMException && failure.name === 'AbortError') ||
        (failure instanceof ApiError && failure.status === 401)) return
      reportFailure(true)
      revision = ''
      refresh()
      delay = Math.max(3000, failure instanceof ApiError && failure.retryAt ? failure.retryAt - Date.now() : 0)
    }
    if (!signal.aborted) timer = window.setTimeout(() => void wait(signal), delay)
  }
  function stop() {
    controller?.abort()
    window.clearTimeout(timer)
  }
  function resume() {
    stop()
    if (document.hidden) return
    revision = ''
    controller = new AbortController()
    void wait(controller.signal)
  }
  function offline() {
    stop()
    reportFailure(true)
  }
  document.addEventListener('visibilitychange', resume)
  window.addEventListener('online', resume)
  window.addEventListener('offline', offline)
  resume()
  return () => {
    stop()
    document.removeEventListener('visibilitychange', resume)
    window.removeEventListener('online', resume)
    window.removeEventListener('offline', offline)
  }
}

export function useLiveUpdates() {
  const [failed, setFailed] = useState(false)
  useEffect(() => watchChanges(setFailed), [])
  return failed
}

export function useAPI<T>(resource: string, { load, pollWhen, enabled = true, decode, view, refreshAfterPurge }: QueryOptions<T> = {}) {
  // 表示形式参与请求身份，不写入用户筛选条件或返回地址。
  const path = view ? resource + (resource.includes('?') ? '&' : '?') + 'view=' + view : resource
  const [revision, setRevision] = useState(0)
  const [state, setState] = useState<{ path: string; revision: number; data?: T; error?: string; reference?: string; retryAt?: number; receivedAt?: number; signal?: AbortSignal }>({ path, revision })
  // 已结束的任务不会轮询。清除后丢弃旧快照，返回标签页时也复查其他设备的变更。
  useLogPurge(enabled && !!refreshAfterPurge, () => {
    setState(previous => ({ path: previous.path, revision: previous.revision }))
    setRevision(value => value + 1)
  })
  const needsPoll = useEffectEvent((data: T) => pollWhen?.(data))
  useEffect(() => {
    if (!enabled) {
      setState({ path, revision })
      return
    }
    setState(previous => previous.path === path ? previous : { path, revision })
    const controller = new AbortController()
    const signal = controller.signal
    let busy = false
    let queued = false
    let timer: number | undefined
    let retryAt = 0

    // 后台更新保留节点、焦点和输入。慢请求期间的变更只补读一次，避免持续写入时饿死查询。
    async function refresh() {
      if (signal.aborted || document.hidden) return
      if (busy) { queued = true; return }
      window.clearTimeout(timer)
      if (retryAt > Date.now()) {
        timer = window.setTimeout(refresh, Math.min(2147483647, retryAt - Date.now()))
        return
      }
      busy = true
      let poll = false
      try {
        const data = await (load ? load(signal) : requestAPI<T>(path, { signal }, undefined, decode))
        if (signal.aborted) return
        setState({ path, revision, data, receivedAt: Date.now(), signal })
        poll = !!needsPoll(data)
      } catch (error) {
        if (signal.aborted) return
        retryAt = error instanceof ApiError ? error.retryAt ?? 0 : 0
        const failed = { path, revision, error: errorMessage(error),
          reference: error instanceof ApiError ? [error.code, error.requestId].filter(Boolean).join(' · ') : undefined,
          retryAt, signal }
        poll = transientFailure(error)
        // 仅同一查询的临时故障保留旧值，权限变化或资源消失立即清空。
        setState(previous => poll && path === previous.path
          ? { ...failed, data: previous.data, receivedAt: previous.receivedAt } : failed)
      } finally {
        busy = false
        if (!signal.aborted && !document.hidden && (queued || poll)) {
          timer = window.setTimeout(refresh, queued ? 0 : 2000)
        }
        queued = false
      }
    }
    void refresh()
    window.addEventListener(dataChanged, refresh)
    return () => {
      controller.abort()
      window.clearTimeout(timer)
      window.removeEventListener(dataChanged, refresh)
    }
  }, [path, revision, enabled, decode, load])
  const current = state.path === path && state.revision === revision && !state.signal?.aborted
  const refreshing = revision !== state.revision
  const data = enabled && state.path === path && (current || refreshing) ? state.data : undefined
  const failed = enabled && current && state.error
  const lastSuccess = failed && data !== undefined && state.receivedAt !== undefined
    ? ' 当前显示上次成功读取的数据（' + formatTime(state.receivedAt * 1000) + '），请重新加载。' : ''
  return {
    data,
    // 仅标明当前手动读取修订已成功返回；加载中或读取失败时旧快照不能用于恢复写入。
    ...(current && !failed && data !== undefined ? { readRevision: state.revision } : {}),
    ...(failed && state.retryAt ? { retryAt: state.retryAt } : {}),
    ...(failed && state.reference ? { reference: state.reference } : {}),
    error: failed ? failed + lastSuccess : undefined,
    loading: enabled && (!current || (state.data === undefined && !state.error)),
    reload: () => setRevision(value => value + 1),
  }
}

export function formatTime(us: number | { readonly rawJSON: string }) {
  // 负时间也按毫秒向下取整，余数补回微秒。避免边界日期被舍入到下一天。
  if (typeof us === 'number' && !Number.isSafeInteger(us)) return '—'
  const micros = BigInt(typeof us === 'number' ? us : us.rawJSON)
  const remainder = (micros % 1000n + 1000n) % 1000n
  const date = new Date(Number((micros - remainder) / 1000n))
  if (Number.isNaN(date.getTime())) return '—'
  const pad = (value: number, width = 2) => String(value).padStart(width, '0')
  const day = [pad(date.getFullYear(), 4), pad(date.getMonth() + 1), pad(date.getDate())].join('-')
  const time = [date.getHours(), date.getMinutes(), date.getSeconds()].map(value => pad(value)).join(':')
  const fraction = pad(date.getMilliseconds(), 3) + (remainder ? pad(Number(remainder), 3) : '')
  return day + ' ' + time + '.' + fraction + ' 本地时间'
}

export function filterTime(us: string | null) {
  if (!us || !/^-?\d{1,19}$/.test(us)) return ''
  return formatTime({ rawJSON: us }).replace(/(?:\.000)? 本地时间$/, '')
}

export function datetimeValue(us: string | null) {
  const time = filterTime(us)
  return /^\d{4}-/.test(time) ? time.slice(0, 19).replace(' ', 'T') : ''
}

// 用本地时间往返校验候选 UTC 时刻，避免 Date.parse 静默跨过夏令时缺口。
export function localTimeCandidates(text: string): string[] {
  const value = text.length === 16 ? text + ':00' : text
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}$/.test(value)) return []
  const wall = Date.parse(value + 'Z')
  if (!Number.isFinite(wall)) return []
  // 从转换点两侧收集时区偏移，覆盖普通日期、夏令时回拨和半小时偏移。
  const day = 86_400_000
  const candidates = new Set([Date.parse(value)])
  for (const days of [-2, -1, 0, 1, 2]) {
    const sample = wall + days * day
    const local = datetimeValue(String(BigInt(sample) * 1000n))
    const offset = sample - Date.parse(local + 'Z')
    if (Number.isFinite(offset)) candidates.add(wall + offset)
  }
  return [...candidates].filter(Number.isFinite).sort((a, b) => a - b)
    .map(ms => String(BigInt(ms) * 1000n)).filter(us => datetimeValue(us) === value)
}

export function originalTimeCandidate(candidates: string[], original: string | null) {
  if (!original || !/^-?\d{1,19}$/.test(original)) return undefined
  const micros = BigInt(original)
  return candidates.find(candidate => micros >= BigInt(candidate) && micros < BigInt(candidate) + 1_000_000n)
}

export function timeOffsetLabel(us: string) {
  const minutes = -new Date(Number(BigInt(us) / 1000n)).getTimezoneOffset()
  const absolute = Math.abs(minutes)
  return 'UTC' + (minutes < 0 ? '-' : '+') + String(Math.floor(absolute / 60)).padStart(2, '0') +
    ':' + String(absolute % 60).padStart(2, '0')
}

export function timeFilterValue(text: string, original: string | null, occurrence?: string) {
  const candidates = localTimeCandidates(text)
  if (!candidates.length) throw new Error('该本地时间不存在或无效，请重新选择时间。')
  const retained = originalTimeCandidate(candidates, original)
  // 未更改的时刻保留原 URL 的微秒值；重复时间可显式选择另一个偏移。
  const selected = occurrence || retained || (candidates.length === 1 ? candidates[0] : undefined)
  if (!selected || !candidates.includes(selected)) throw new Error('该本地时间出现两次，请选择对应的 UTC 偏移。')
  return selected === retained && original !== null ? original : selected
}

export function validateTimeRange(params: URLSearchParams) {
  const from = params.get('from_us')
  const to = params.get('to_us')
  if (from !== null && to !== null && BigInt(from) > BigInt(to)) {
    throw new Error('结束时间须等于或晚于起始时间，请核对 UTC 偏移。')
  }
}

export function filterParams(form: HTMLFormElement, applied: URLSearchParams) {
  const params = new URLSearchParams()
  const fields = new FormData(form)
  fields.forEach((value, key) => {
    if (key === 'from_us_occurrence' || key === 'to_us_occurrence') return
    const text = String(value).trim()
    if (!text) return
    const occurrence = fields.get(key + '_occurrence')
    params.set(key, key.endsWith('_us') ? timeFilterValue(text, applied.get(key), typeof occurrence === 'string' ? occurrence : undefined) : text)
  })
  validateTimeRange(params)
  return params
}
