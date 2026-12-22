import { Icon } from '../../shared/ui/Icon'
import { Checkbox, Input, Select } from 'antd'

export interface Connection {
  address: string
  user: string
  log_path: string
  generation_path: string
  host_key_file: string
  private_key_file: string
  allow_generation_handoff?: boolean
}

export interface Access {
  targets: string[]
  host_keys: string[]
  client_keys: string[]
}

// 兼容旧服务的 null 列表；未知类型也不进入表单渲染。
export function normalizeAccess(access?: Partial<Record<keyof Access, unknown>>): Access {
  const names = (value: unknown) => Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : []
  return { targets: names(access?.targets), host_keys: names(access?.host_keys), client_keys: names(access?.client_keys) }
}

export function connectionDraft(connection?: Connection, targets: string[] = []) {
  const address = connection?.address ?? (targets.length === 1 ? targets[0] : '')
  const split = address.lastIndexOf(':')
  const ip = split < 0 || address.includes('/') ? '' : address.slice(0, split).replace(/^\[|\]$/g, '')
  return {
    ip, port: split < 0 ? '22' : address.slice(split + 1),
    user: connection?.user ?? '', log_path: connection?.log_path ?? '', generation_path: connection?.generation_path ?? '',
    host_key_file: connection?.host_key_file ?? '', private_key_file: connection?.private_key_file ?? '',
    allow_generation_handoff: connection?.allow_generation_handoff ?? false,
  }
}

type Draft = ReturnType<typeof connectionDraft>

export function asConnection({ ip, port, ...fields }: Draft): Connection {
  const host = ip.trim().replace(/^\[|\]$/g, '')
  return { ...fields, address: (host.includes(':') ? '[' + host + ']' : host) + ':' + port, user: fields.user.trim() }
}

const hints: Record<string, string> = {
  address: '请检查 IP 和端口是否在授权范围内。',
  user: '请填写只读账号，最长 64 字节。',
  log_path: '请输入完整的日志文件绝对路径，不含 .. 或反斜杠。',
  generation_path: '请输入代次文件的绝对路径，须与日志路径不同。',
  host_key_file: '请选择已核验的主机公钥。',
  private_key_file: '请选择只读账号使用的客户端密钥。',
}

export function ConnectionFields({ draft, access, onChange, invalid }: {
  draft: Draft; access: Access; onChange: (next: Draft) => void; invalid: string
}) {
  access = normalizeAccess(access)
  function field(name: string) {
    return invalid === '/connection/' + name ? { 'aria-invalid': true, 'aria-describedby': 'connection-error', status: 'error' as const } : {}
  }
  function message(name: string) {
    return invalid === '/connection/' + name && <small className="error-message" id="connection-error">{hints[name]}</small>
  }
  function keySelect(name: 'host_key_file' | 'private_key_file', label: string, keys: string[]) {
    return <div className="field">
      <label htmlFor={name}>{label}</label>
      <Select id={name} value={draft[name] || undefined} placeholder="选择密钥文件" aria-required
        options={keys.map(value => ({ value, label: value }))} {...field(name)}
        onChange={value => onChange({ ...draft, [name]: value })} />
      <small>{name === 'host_key_file' ? '校验远端主机身份，防止连错服务器。' : '用于登录只读账号，仅保存文件名。'}</small>
      {message(name)}
      {!keys.length && <small role="status">缺少{label}。请部署者核对授权目录挂载、文件类型和读取权限后重启 API，再刷新授权选项。</small>}
    </div>
  }
  return <div className="source-connection">
    <div className="field full connection-heading">
      <h3><Icon name="lock" />SFTP 连接</h3>
      <small>授权范围　{access.targets.join('、')}</small>
    </div>
    <div className="source-endpoint">
      <div className="field"><label htmlFor="source-ip">主机 IP</label>
        <Input id="source-ip" value={draft.ip} spellCheck={false} required placeholder="192.0.2.10" {...field('address')}
          onChange={event => onChange({ ...draft, ip: event.target.value })} />
        <small>授权范围内的地址。</small>{message('address')}</div>
      <div className="field"><label htmlFor="source-port">SFTP 端口</label>
        <Input id="source-port" value={draft.port} type="number" min={1} max={65535} required {...field('address')}
          onChange={event => onChange({ ...draft, port: event.target.value })} /><small>服务端口，默认 22。</small></div>
    </div>
    <div className="field"><label htmlFor="source-user">只读账号</label>
      <Input id="source-user" value={draft.user} spellCheck={false} autoComplete="off" required maxLength={64} {...field('user')}
        onChange={event => onChange({ ...draft, user: event.target.value })} />
      <small>远端可读取这两个文件的用户名。</small>
      {message('user')}</div>
    {keySelect('host_key_file', '固定主机公钥', access.host_keys)}
    {keySelect('private_key_file', '客户端私钥', access.client_keys)}
    <div className="field"><label htmlFor="source-log">日志文件路径</label>
      <Input id="source-log" value={draft.log_path} spellCheck={false} required placeholder="/export/ssh.log" {...field('log_path')}
        onChange={event => onChange({ ...draft, log_path: event.target.value })} />
      <small>要拉取的远端日志绝对路径。</small>
      {message('log_path')}</div>
    <div className="field"><label htmlFor="source-generation">代次文件路径</label>
      <Input id="source-generation" value={draft.generation_path} spellCheck={false} required placeholder="/export/generation" {...field('generation_path')}
        onChange={event => onChange({ ...draft, generation_path: event.target.value })} />
      {message('generation_path')}
      <small>记录日志唯一标识的远端文件，用于识别替换。</small></div>
    <div className="field full">
      <Checkbox checked={draft.allow_generation_handoff}
        onChange={event => onChange({ ...draft, allow_generation_handoff: event.target.checked })}>允许受控日志轮转</Checkbox>
      <small>轮转后接续读取新文件。仅在来源支持 handoff-v1 交接声明时开启。</small>
    </div>
  </div>
}
