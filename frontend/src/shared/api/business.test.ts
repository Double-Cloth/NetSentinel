import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './client'
import { watchChanges, timeFilterValue, transientFailure, errorMessage, requestAPI, jsonRequest, datetimeValue, formatTime, localTimeCandidates, timeOffsetLabel, validateTimeRange } from './business'

afterEach(() => {
  vi.unstubAllEnvs()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('业务 API', () => {
  it('写入使用同源 Cookie、CSRF 与 JSON', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ data: { id: 'user' } })))
    vi.stubGlobal('fetch', fetch)
    await expect(requestAPI('/users', jsonRequest('POST', { role: 'auditor' }), 'csrf')).resolves.toEqual({ id: 'user' })
    const [url, options] = fetch.mock.calls[0]
    expect(url).toBe('/api/v1/users')
    expect(options.credentials).toBe('same-origin')
    expect(options.headers.get('X-CSRF-Token')).toBe('csrf')
    expect(options.headers.get('Content-Type')).toBe('application/json')
  })
  it('multipart 保留浏览器生成的 boundary', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(JSON.stringify({ data: { reused: false } })))
    vi.stubGlobal('fetch', fetch)
    await requestAPI('/datasets', { method: 'POST', body: new FormData() }, 'csrf')
    expect(fetch.mock.calls[0][1].headers.has('Content-Type')).toBe(false)
  })
  it('409 保留状态、服务消息和请求标识', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { message: '版本冲突' }, request_id: 'request' }), { status: 409 })))
    await expect(requestAPI('/users')).rejects.toMatchObject({ status: 409, message: '版本冲突', requestId: 'request' })
  })
  it('拒绝无效响应', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('<html>proxy error</html>')))
    await expect(requestAPI('/users')).rejects.toMatchObject({ message: '服务响应格式无效，请重试。' })
  })
  it('区分取消与网络失败', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new Error('offline')))
    await expect(requestAPI('/users')).rejects.toMatchObject({ status: 0 })
    const controller = new AbortController(); controller.abort('cancelled')
    await expect(requestAPI('/users', { signal: controller.signal })).rejects.toBe('cancelled')
  })
  it.each(['等待响应', '读取正文'])('%s超时后提示重试', async (phase) => {
    const deadline = new AbortController()
    vi.spyOn(AbortSignal, 'timeout').mockReturnValue(deadline.signal)
    vi.stubGlobal('fetch', vi.fn((_url, { signal }: RequestInit) => {
      if (phase === '读取正文') {
        return Promise.resolve(new Response(new ReadableStream({
          start(stream) {
            signal?.addEventListener('abort', () => stream.error(signal.reason))
          },
        })))
      }
      return new Promise((_resolve, reject) => {
        signal?.addEventListener('abort', () => reject(signal.reason))
      })
    }))
    const request = requestAPI('/tasks')
    deadline.abort(new DOMException('timed out', 'TimeoutError'))
    await expect(request).rejects.toMatchObject({ status: 0, message: '请求超时，请重试。' })
  })
  it('401 通知登录入口，时间筛选回填本地时间', async () => {
    const dispatchEvent = vi.fn()
    vi.stubGlobal('window', { dispatchEvent })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 401 })))
    await expect(requestAPI('/users')).rejects.toMatchObject({ status: 401 })
    expect(dispatchEvent.mock.calls[0][0].type).toBe('netsentinel:session-expired')
    expect(datetimeValue('1796032800000000')).toBe('2026-11-30T10:00:00')
    expect(datetimeValue('invalid')).toBe('')
  })
  it.each(['GET', 'POST'])('%s 请求收到成功头后断流，标记为临时故障', async method => {
    const response = new Response(new ReadableStream({ start(stream) { stream.error(new TypeError('断流')) } }),
      { headers: { 'X-Request-ID': 'test-id' } })
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response))
    await expect(requestAPI('/tasks', { method })).rejects.toMatchObject({
      status: 0, requestId: 'test-id', message: expect.stringContaining(method === 'POST' ? '先核对' : '传输中断'),
    })
  })
  it('读取响应正文时取消仍保留取消原因', async () => {
    const controller = new AbortController()
    const response = new Response(new ReadableStream({
      start(stream) {
        controller.signal.addEventListener('abort', () => stream.error(controller.signal.reason))
      },
    }))
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response))
    const result = requestAPI('/tasks', { signal: controller.signal })
    await Promise.resolve()
    controller.abort('切换页面')
    await expect(result).rejects.toBe('切换页面')
  })
  it('保留微秒，覆盖纪元之前与精确解码的时间边界', () => {
    expect(formatTime(-1)).toBe('1969-12-31 23:59:59.999999 本地时间')
    expect(formatTime({ rawJSON: '-62135596799999999' })).toBe('0001-01-01 00:00:00.000001 本地时间')
    expect(formatTime({ rawJSON: '253402300799999999' })).toBe('9999-12-31 23:59:59.999999 本地时间')
  })
})

it('已取消的旧响应不能使新会话失效', async () => {
  const controller = new AbortController()
  const dispatchEvent = vi.fn()
  vi.stubGlobal('window', { dispatchEvent })
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{}', { status: 401 })))
  const result = requestAPI('/tasks', { signal: controller.signal })
  controller.abort('已切换页面')
  await expect(result).rejects.toBe('已切换页面')
  expect(dispatchEvent).not.toHaveBeenCalled()
  expect(datetimeValue('-1')).toBe('1969-12-31T23:59:59')
})

it('权限、版本、解析和未实现错误均不能复用旧快照', () => {
  for (const status of [401, 403, 404, 409, 422, 501]) expect(transientFailure(new ApiError('', status))).toBe(false)
  for (const status of [0, 429, 502, 503]) expect(transientFailure(new ApiError('', status))).toBe(true)
  expect(errorMessage(new ApiError('拒绝', 403, 'test', [], 'ORIGIN_DENIED'))).toContain('访问地址')
  expect(errorMessage(new ApiError('拒绝', 409, 'test', [], 'RAW_INTEGRITY_FAILED'))).toContain('行摘要')
  expect(datetimeValue('253402300799999999')).toBe('9999-12-31T23:59:59')
})

it('创建和重跑复核任务共享 JSON 请求头，不为普通写入附加幂等键', () => {
  expect(new Headers(jsonRequest('POST', {}, 'synthetic').headers).get('Idempotency-Key')).toBe('synthetic')
  expect(new Headers(jsonRequest('PATCH', {}).headers).has('Idempotency-Key')).toBe(false)
})

it('北京时间跨日显示，回填保留微秒，编辑后提交 UTC 微秒', () => {
  vi.stubEnv('TZ', 'Asia/Shanghai')
  expect(formatTime(-1)).toBe('1970-01-01 07:59:59.999999 本地时间')
  expect(formatTime(57600000001)).toBe('1970-01-02 00:00:00.000001 本地时间')
  expect(datetimeValue('57600000001')).toBe('1970-01-02T00:00:00')
  expect(timeFilterValue('1970-01-02T00:00', '57600000001')).toBe('57600000001')
  expect(timeFilterValue('1970-01-02T00:00:01', null)).toBe('57601000000')
})

it('重提筛选保留原微秒边界，编辑本地时间后精确换算', () => {
  expect(timeFilterValue('1970-01-01T00:00', '1')).toBe('1')
  expect(timeFilterValue('1969-12-31T23:59:59', '-1')).toBe('-1')
  expect(timeFilterValue('2026-11-30T10:00', '1796032800123456')).toBe('1796032800123456')
  expect(timeFilterValue('2026-11-30T10:00:01', '1796032800123456')).toBe('1796032801000000')
  expect(timeFilterValue('9999-12-31T23:59:59', null)).toBe('253402300799000000')
})

it('业务提示说明解决办法，将请求编号和错误码留给排查信息', () => {
  const message = errorMessage(new ApiError('文件或解析配置无效：/source_host', 422, 'request-id', [{ path: '/source_host', message: '' }], 'CONFIG_INVALID'))
  expect(message).toContain('来源主机名')
  expect(message).not.toMatch(/source_host|request-id|CONFIG_INVALID/)
})

it('共用变更通知只在握手、标识变化和恢复可见时复查，隐藏及卸载取消等待', async () => {
  vi.useFakeTimers()
  const doc = Object.assign(new EventTarget(), { hidden: false })
  const win = Object.assign(new EventTarget(), { setTimeout, clearTimeout })
  vi.stubGlobal('document', doc)
  vi.stubGlobal('window', win)
  const refresh = vi.fn()
  win.addEventListener('netsentinel:data-changed', refresh)
  const revisions = ['one', 'one', 'two']
  const fetch = vi.fn(async (_url: string, options: RequestInit) => {
    const revision = revisions.shift()
    if (revision) return new Response(JSON.stringify({ data: { revision } }))
    return new Promise<Response>((_, reject) => options.signal?.addEventListener('abort', () => reject(options.signal?.reason)))
  })
  vi.stubGlobal('fetch', fetch)
  const stop = watchChanges(vi.fn())
  await vi.advanceTimersByTimeAsync(20)
  expect(refresh).toHaveBeenCalledTimes(2)
  expect(fetch.mock.calls.map(([url]) => url)).toEqual(['/api/v1/changes', '/api/v1/changes?since=one',
    '/api/v1/changes?since=one', '/api/v1/changes?since=two'])
  doc.hidden = true
  doc.dispatchEvent(new Event('visibilitychange'))
  expect(fetch.mock.calls[3][1].signal?.aborted).toBe(true)
  doc.hidden = false
  doc.dispatchEvent(new Event('visibilitychange'))
  expect(fetch.mock.calls[4][0]).toBe('/api/v1/changes')
  stop()
  expect(fetch.mock.calls[4][1].signal?.aborted).toBe(true)
  win.dispatchEvent(new Event('online'))
  expect(fetch).toHaveBeenCalledTimes(5)
})

it('变更接口异常时通知页面补读，断网暂停，恢复后同一标识也要重新同步', async () => {
  vi.useFakeTimers()
  const doc = Object.assign(new EventTarget(), { hidden: false })
  const win = Object.assign(new EventTarget(), { setTimeout, clearTimeout })
  vi.stubGlobal('document', doc)
  vi.stubGlobal('window', win)
  const refreshed = vi.fn()
  win.addEventListener('netsentinel:data-changed', refreshed)
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({ data: { revision: 'one' } }))
    .mockResolvedValueOnce(Response.json({ data: { revision: {} } }))
    .mockResolvedValueOnce(Response.json({}, { status: 503 }))
    .mockResolvedValueOnce(Response.json({ data: { revision: 'one' } }))
    .mockImplementation((_url, options: RequestInit) => new Promise((_, reject) =>
      options.signal?.addEventListener('abort', () => reject(options.signal?.reason))))
  vi.stubGlobal('fetch', fetch)
  const failure = vi.fn()
  const stop = watchChanges(failure)
  await vi.advanceTimersByTimeAsync(20)
  expect(fetch).toHaveBeenCalledTimes(2)
  expect(failure).toHaveBeenLastCalledWith(true)
  expect(refreshed).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(3000)
  expect(fetch.mock.calls[2][0]).toBe('/api/v1/changes')
  expect(refreshed).toHaveBeenCalledTimes(3)
  win.dispatchEvent(new Event('offline'))
  await vi.advanceTimersByTimeAsync(6000)
  expect(fetch).toHaveBeenCalledTimes(3)
  win.dispatchEvent(new Event('online'))
  await vi.advanceTimersByTimeAsync(20)
  expect(failure).toHaveBeenLastCalledWith(false)
  expect(refreshed).toHaveBeenCalledTimes(4)
  expect(fetch.mock.calls[4][0]).toBe('/api/v1/changes?since=one')
  stop()
  expect(fetch.mock.calls[4][1].signal.aborted).toBe(true)
})

it('纽约夏令时跳过的本地时间拒绝转换并保留相邻有效时间', () => {
  vi.stubEnv('TZ', 'America/New_York')
  expect(localTimeCandidates('2026-03-08T02:30')).toEqual([])
  expect(() => timeFilterValue('2026-03-08T02:30', null)).toThrow('不存在')
  expect(timeFilterValue('2026-03-08T01:59:59', null)).toBe('1772953199000000')
  expect(timeFilterValue('2026-03-08T03:00:00', null)).toBe('1772953200000000')
})

it('回拨重复时间明确选择偏移，并保留原有微秒边界', () => {
  vi.stubEnv('TZ', 'America/New_York')
  const [early, late] = localTimeCandidates('2026-11-01T01:30')
  expect([early, late]).toEqual(['1793511000000000', '1793514600000000'])
  expect([timeOffsetLabel(early), timeOffsetLabel(late)]).toEqual(['UTC-04:00', 'UTC-05:00'])
  expect(() => timeFilterValue('2026-11-01T01:30', null)).toThrow('UTC 偏移')
  expect(timeFilterValue('2026-11-01T01:30', null, late)).toBe(late)
  expect(timeFilterValue('2026-11-01T01:30', '1793514600000001', late)).toBe('1793514600000001')
  expect(timeFilterValue('2026-11-01T01:30', '1793514600000001', early)).toBe(early)
  expect(() => timeFilterValue('2026-11-01T01:30', null, '0')).toThrow('UTC 偏移')
})

it('UTC 微秒比较允许回拨时有效范围，拒绝真正倒序和同秒微秒倒序', () => {
  expect(() => validateTimeRange(new URLSearchParams('from_us=1793511900000000&to_us=1793513700000000'))).not.toThrow()
  expect(() => validateTimeRange(new URLSearchParams('from_us=1793513700000000&to_us=1793511900000000'))).toThrow('结束时间')
  expect(() => validateTimeRange(new URLSearchParams('from_us=2&to_us=1'))).toThrow('结束时间')
  expect(() => validateTimeRange(new URLSearchParams('from_us=1&to_us=1'))).not.toThrow()
  expect(() => validateTimeRange(new URLSearchParams('to_us=1'))).not.toThrow()
})

it('半小时回拨同样提供两个不同时刻', () => {
  vi.stubEnv('TZ', 'Australia/Lord_Howe')
  const candidates = localTimeCandidates('2026-04-05T01:45')
  expect(candidates).toHaveLength(2)
  expect(BigInt(candidates[1]) - BigInt(candidates[0])).toBe(1_800_000_000n)
  expect(candidates.map(timeOffsetLabel)).toEqual(['UTC+11:00', 'UTC+10:30'])
})

it('历史时区的秒级偏移仍能按本地时间准确转换', () => {
  vi.stubEnv('TZ', 'Asia/Shanghai')
  const value = '1900-01-01T00:00:00'
  expect(timeFilterValue(value, null)).toBe(String(BigInt(Date.parse(value)) * 1000n))
  expect(datetimeValue(timeFilterValue(value, null))).toBe(value)
})
