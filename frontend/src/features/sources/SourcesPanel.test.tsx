import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, expect, it, vi } from 'vitest'
import * as business from '../../shared/api/business'
import { RecentSources } from '../overview/RecentSources'
import { asConnection, connectionDraft } from './ConnectionFields'
import { SourceJSON } from './SourceJSON'
import { connectionChanged, entryConnection, manifestTemplate, readManifest } from './sourceManifest'
import { SourceDetail, SourcesPanel } from './SourcesPanel'
import { watchSuccessAge } from './SuccessAge'

afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers(); vi.unstubAllGlobals() })

const source = { id: 'S1', name: 'test-host', format: 'ssh_rfc3339', health: 'pending', enabled: false,
  last_success_at_us: null, next_collection_at_us: null, next_offset: 0, next_line: 1, interval_seconds: 60 }
const page = { items: [source], limit: 25, offset: 0, has_more: false }
const props = { session: { user: { id: 'fixture', username: 'manager', role: 'admin' as const },
  permissions: ['sources.manage', 'sources.test', 'sources.retry', 'sources.delete'], csrf_token: '' }, search: '', go: vi.fn(), onNavigate: vi.fn() }

it('成功时间按服务端秒边界更新，隐藏暂停，恢复追平，销毁后停止', () => {
  vi.useFakeTimers()
  const tab = Object.assign(new EventTarget(), { hidden: false })
  vi.stubGlobal('window', globalThis)
  vi.stubGlobal('document', tab)
  const seconds: number[] = []
  const stop = watchSuccessAge(9_750_000, value => seconds.push(value))
  vi.advanceTimersByTime(249)
  expect(seconds).toEqual([9])
  vi.advanceTimersByTime(1001)
  expect(seconds).toEqual([9, 10, 11])
  tab.hidden = true
  tab.dispatchEvent(new Event('visibilitychange'))
  vi.advanceTimersByTime(4000)
  tab.hidden = false
  tab.dispatchEvent(new Event('visibilitychange'))
  expect(seconds).toEqual([9, 10, 11, 15])
  stop()
  tab.dispatchEvent(new Event('visibilitychange'))
  vi.advanceTimersByTime(2000)
  expect(seconds).toEqual([9, 10, 11, 15])
})

it.each([null, 0, 9_750_000])('工作台仅在来源提供成功时长时计时，年龄 %s', age => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: { ...page, items: [{ ...source, last_success_age_us: age }] },
    loading: false, reload: vi.fn(), error: undefined })
  const html = renderToStaticMarkup(<RecentSources {...props} />)
  if (age === null) expect(html).not.toContain('秒前成功')
  else expect(html).toContain(Math.floor(age / 1e6) + ' 秒前成功')
})

it('管理员可在列表直接增删，审计员只能查看主机', () => {
  vi.spyOn(business, 'useAPI').mockReturnValue({ data: page, loading: false, reload: vi.fn(), error: undefined })
  const admin = renderToStaticMarkup(<SourcesPanel {...props} />)
  const reader = renderToStaticMarkup(<SourcesPanel {...props} session={{ ...props.session,
    user: { ...props.session.user, role: 'auditor' }, permissions: [] }} />)
  for (const label of ['添加主机', '删除主机 test-host']) {
    expect(admin).toContain(label)
    expect(reader).not.toContain(label)
  }
  expect(admin).toContain('aria-haspopup="dialog"')
  expect(admin).not.toContain('id="source-name"')
  expect(reader).toContain('href="/sources/S1"')
})

it.each([undefined, 'g1'])('仅在尚无采集断点时提示历史告警风险，代次为 %s', generation => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/log-sources/S1' ? { ...source, health: 'disabled', generation }
      : path === '/log-sources/options' ? undefined : { ...page, items: [] },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<SourceDetail {...props} id="S1" />)
  expect(html.includes('历史记录也可能触发告警')).toBe(!generation)
  expect(html.includes('aria-describedby="source-first-read"')).toBe(!generation)
})

it('已删除主机的历史链接不再提供管理操作', () => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/log-sources/S1' ? { ...source, health: 'deleted' } : { ...page, items: [] },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<SourceDetail {...props} id="S1" />)
  expect(html).toContain('主机已删除')
  expect(html).toContain('查看此来源的采集批次')
  expect(html).not.toMatch(/编辑采集设置|测试连接与预览|重试采集/)
})

it('地址与端口独立编辑，正确处理网段、单个目标和 IPv6', () => {
  expect(connectionDraft(undefined, ['192.0.2.0/24:2222'])).toMatchObject({ ip: '', port: '2222' })
  const draft = connectionDraft(undefined, ['[2001:db8::1]:22'])
  expect(draft).toMatchObject({ ip: '2001:db8::1', port: '22' })
  expect(asConnection({ ...draft, port: '2222' }).address).toBe('[2001:db8::1]:2222')
  expect(asConnection({ ...draft, ip: '192.0.2.5' }).address).toBe('192.0.2.5:22')
})

it('管理员可编辑连接与轮转，审计者不请求密钥选项', () => {
  const connection = { address: '192.0.2.5:22', user: 'reader', log_path: '/export/ssh.log', generation_path: '/export/generation',
    host_key_file: 'host.pub', private_key_file: 'client', allow_generation_handoff: true }
  const mock = vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/log-sources/S1' ? { ...source, health: 'disabled', connection }
      : path === '/log-sources/connection-options' ? { targets: ['192.0.2.0/24:22'], host_keys: ['host.pub'], client_keys: ['client'] }
      : { ...page, items: [] },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<SourceDetail {...props} id="S1" />)
  for (const text of ['主机 IP', 'SFTP 端口', '只读账号', '固定主机公钥', '客户端私钥', '允许受控日志轮转', '192.0.2.5', '/export/ssh.log']) {
    expect(html).toContain(text)
  }
  expect(html).not.toContain('<textarea')
  mock.mockClear()
  const reader = renderToStaticMarkup(<SourceDetail {...props} id="S1" session={{ ...props.session,
    user: { ...props.session.user, role: 'auditor' }, permissions: [] }} />)
  expect(reader).not.toMatch(/编辑 sources[.]json|客户端私钥|192[.]0[.]2[.]5|host[.]pub/)
  expect(mock.mock.calls.some(([path]) => path.endsWith('/connection-options'))).toBe(false)
})

it('待授权主机可选择清单、手动配置或暂存，未选择条目时不能误存为待授权', () => {
  vi.spyOn(business, 'useAPI').mockImplementation(path => ({
    data: path === '/log-sources/S1' ? source : path === '/log-sources/options' ? [] : { ...page, items: [], targets: [] },
    loading: false, error: undefined, reload: vi.fn(),
  }))
  const html = renderToStaticMarkup(<SourceDetail {...props} id="S1" />)
  for (const text of ['手动配置 SFTP', '编辑 sources.json', '绑定授权条目', '稍后配置', '暂无未绑定条目', '检查新日志的间隔']) {
    expect(html).toContain(text)
  }
  expect(html).toMatch(/<button[^>]*disabled[^>]*><span>保存日志源/)
  expect(html).not.toContain('id="source-ip"')
})

const connection = { address: '[2001:db8::1]:2222', user: 'reader', log_path: '/export/ssh.log',
  generation_path: '/export/generation', host_key_file: 'host.pub', private_key_file: 'reader' }
const entry = { ref: 'host-1', label: '主机一', ...connection }

it('表单转清单再转回连接，保留 IPv6 与密钥引用，忽略清单元数据和缺省开关', () => {
  const manifest = readManifest(manifestTemplate(asConnection(connectionDraft(connection)), '主机一'))
  expect(manifest.error).toBe('')
  expect(manifest.entries[0]).toMatchObject({ ref: 'source-1', label: '主机一' })
  const result = entryConnection(manifest.entries[0])
  expect(result).toEqual({ ...connection, allow_generation_handoff: false })
  expect(connectionChanged(result, connection)).toBe(false)
  expect(connectionChanged({ ...result, allow_generation_handoff: true }, connection)).toBe(true)
})

it('整份清单可编辑、格式化和下载，多条时提供明确的保存选择', () => {
  const raw = JSON.stringify([entry, { ...entry, ref: 'two', label: '带有 "引号": 第二台', address: '192.0.2.2:22' }])
  const manifest = readManifest(raw)
  expect(manifest.error).toBe('')
  expect(entryConnection(manifest.entries[1])).toEqual({ ...connection, address: '192.0.2.2:22' })
  const html = renderToStaticMarkup(<SourceJSON raw={raw} {...manifest} invalid="" onChange={vi.fn()} onSelect={vi.fn()} />)
  for (const text of ['<textarea', 'id="source-json"', '打开文件', '格式化', '下载清单', '本次保存的条目', '字段说明与可用密钥']) {
    expect(html).toContain(text)
  }
})

it.each([
  ['[', 'JSON 格式'], ['{}', '1–32'], ['[]', '1–32'], ['[null]', '对象'],
  [JSON.stringify(Array(33).fill(entry)), '1–32'], ['测'.repeat(22000), '64 KiB'],
  [JSON.stringify([entry, entry]), 'ref 重复'],
  [JSON.stringify([entry]).replace('"ref":', '"ref":"old","ref":'), '重复填写'],
  [JSON.stringify([{ ...entry, password: '禁止' }]), '不支持字段'],
  [JSON.stringify([{ ...entry, allow_generation_handoff: 1 }]), 'allow_generation_handoff'],
  [JSON.stringify([{ ...entry, user: null }]), 'user'],
  [JSON.stringify([{ ...entry, address: '999.1.1.1:22' }]), 'address'],
  [JSON.stringify([{ ...entry, host_key_file: '../host.pub' }]), 'host_key_file'],
  [JSON.stringify([{ ...entry, generation_path: entry.log_path }]), 'generation_path'],
])('错误清单给出字段或格式提示（用例 %#）', (raw, expected) => {
  expect(readManifest(raw).error).toContain(expected)
})
