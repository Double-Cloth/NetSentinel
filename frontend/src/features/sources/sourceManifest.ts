import type { Connection } from './ConnectionFields'

export const maxManifestBytes = 64 * 1024
export type ManifestEntry = Connection & { ref: string; label: string }

export function manifestTemplate({ address, ...connection }: Connection, name: string) {
  const ref = /^[A-Za-z0-9_-]{1,64}$/.test(name) ? name : 'source-1'
  return JSON.stringify([{ ref, label: name || ref, address, ...connection }], null, 2)
}

const fields = ['ref', 'label', 'address', 'user', 'log_path', 'generation_path', 'host_key_file', 'private_key_file']
const bytes = (text: string) => new TextEncoder().encode(text).length

function entryError(entry: ManifestEntry) {
  for (const key of fields) {
    const value = entry[key as keyof ManifestEntry]
    if (typeof value !== 'string' || !value.trim() || /\p{Cc}/u.test(value)) return key + ' 应填写非空文本，不能含控制字符。'
  }
  if (!/^[A-Za-z0-9_-]{1,64}$/.test(entry.ref)) return 'ref 只允许 1–64 个英文字母、数字、下划线或短横线。'
  if (entry.label.trim() !== entry.label || bytes(entry.label) > 128) return 'label 最长 128 字节，首尾不能留空。'
  const address = /^((?:\d{1,3}\.){3}\d{1,3}|\[[a-fA-F0-9:.]+\]):(\d{1,5})$/.exec(entry.address)
  if (!address || +address[2] < 1 || +address[2] > 65535 || !validIP(address[1])) {
    return 'address 请填写 IP 和端口，如 192.0.2.10:22 或 [2001:db8::1]:22。'
  }
  if (entry.user.trim() !== entry.user || bytes(entry.user) > 64) return 'user 最长 64 字节，首尾不能留空。'
  for (const key of ['log_path', 'generation_path'] as const) {
    const path = entry[key]
    if (!path.startsWith('/') || path.includes('\\') || bytes(path) > 1024 ||
      path.slice(1).split('/').some(part => !part || part === '.' || part === '..')) return key + ' 应为规范的绝对文件路径。'
  }
  if (entry.log_path === entry.generation_path) return 'generation_path 不能与 log_path 相同。'
  for (const key of ['host_key_file', 'private_key_file'] as const) {
    if (/[\\/:]/.test(entry[key]) || ['.', '..'].includes(entry[key])) return key + ' 只能填写密钥文件名。'
  }
  return ''
}

function validIP(host: string) {
  if (!host.startsWith('[')) return host.split('.').every(part => +part <= 255 && String(+part) === part)
  try { return new URL('http://' + host).hostname !== '' } catch { return false }
}

export function readManifest(raw: string): { entries: ManifestEntry[]; error: string } {
  const fail = (error: string) => ({ entries: [], error })
  if (bytes(raw) > maxManifestBytes) return fail('sources.json 不能超过 64 KiB。')
  let data: unknown
  try { data = JSON.parse(raw) } catch (failure) {
    const line = failure instanceof Error && /line (\d+) column (\d+)/.exec(failure.message)
    return fail((line ? '第 ' + line[1] + ' 行第 ' + line[2] + ' 列的 ' : '') + 'JSON 格式有误，请检查引号、逗号和括号。')
  }
  if (!Array.isArray(data) || !data.length || data.length > 32) return fail('请用 [ ] 包住 1–32 条主机配置。')
  const refs = new Set<string>()
  let error = ''
  for (const [index, item] of data.entries()) {
    const prefix = '第 ' + (index + 1) + ' 条 · '
    if (!item || typeof item !== 'object' || Array.isArray(item)) return fail(prefix + '需要一个 JSON 对象。')
    const extra = Object.keys(item).find(key => !fields.includes(key) && key !== 'allow_generation_handoff')
    if (extra !== undefined) return fail(prefix + '不支持字段「' + extra + '」。请勿填写密码或密钥内容。')
    const invalid = fields.find(key => typeof item[key] !== 'string')
    if (invalid) return fail(prefix + invalid + ' 缺失或不是文本。')
    if ('allow_generation_handoff' in item && typeof item.allow_generation_handoff !== 'boolean') {
      return fail(prefix + 'allow_generation_handoff 只能是 true 或 false。')
    }
    if (refs.has(item.ref)) return fail(prefix + 'ref 重复。每个条目需要不同的标识。')
    refs.add(item.ref)
    const message = entryError(item)
    if (message && !error) error = prefix + message
  }
  // 已确认条目为扁平对象。JSON.parse 会覆盖重名字段，须在格式化和保存前拒绝。
  const tokens = raw.match(/"(?:[^"\\]|\\.)*"(?:\s*:)?/g)
  const keys = tokens?.filter(token => token.endsWith(':'))
  if (keys?.length !== data.reduce((count, item) => count + Object.keys(item).length, 0)) return fail('同一条目中不能重复填写字段。')
  // 空字段仍能切回表单补齐。只有完整清单才允许下载或按 JSON 保存。
  return { entries: data, error }
}

export function entryConnection({ ref, label, ...connection }: ManifestEntry): Connection {
  return connection
}

export function connectionChanged(connection: Connection, original?: Connection) {
  // 缺省的交接开关与 false 等价。只改计划时保留原有授权绑定。
  return !original || connection.address !== original.address || connection.user !== original.user ||
    connection.log_path !== original.log_path || connection.generation_path !== original.generation_path ||
    connection.host_key_file !== original.host_key_file || connection.private_key_file !== original.private_key_file ||
    !!connection.allow_generation_handoff !== !!original.allow_generation_handoff
}
