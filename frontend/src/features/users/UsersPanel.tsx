import { useRef, useState, type FormEvent } from 'react'
import { requestAPI, jsonRequest, errorMessage, useAPI, formatTime, sessionCheck, type Page } from '../../shared/api/business'
import type { Session } from '../../shared/api/session'
import { QueryState, Pagination } from '../../shared/ui/QueryState'

type Role = Session['user']['role']
interface ManagedUser { id: string; username: string; role: Role; enabled: boolean; registration_pending: boolean; row_version: number; created_at_us: number }
interface RegistrationSettings { require_approval: boolean; row_version: number }
export const roleNames: Record<Role, string> = { admin: '管理员', analyst: '安全分析员', auditor: '审计者' }

export function UsersPanel({ session }: { session: Session }) {
  if (!session.permissions.includes('users.manage')) return <section className="panel">
    <h2>当前账号</h2><p>{session.user.username} · {roleNames[session.user.role]}（{session.user.role}）</p>
    <p>当前角色可以查看数据集、事件、原文和审计记录。用户管理仅向管理员开放。</p>
  </section>
  return <UserAdministration session={session} />
}

function UserAdministration({ session }: { session: Session }) {
  const [offset, setOffset] = useState(0)
  const query = useAPI<Page<ManagedUser>>(`/users?limit=25&offset=${offset}`)
  const dirty = useRef(false)
  const [saving, setSaving] = useState(false)
  const [editing, setEditing] = useState<ManagedUser | null>(null)
  const [notice, setNotice] = useState('')
  function selectUser(next: ManagedUser | null) {
    if (saving) return
    if (next?.id !== editing?.id || next?.row_version !== editing?.row_version) {
      if (dirty.current && !window.confirm('放弃当前尚未保存的用户信息？')) return
      dirty.current = false
      setEditing(next)
    }
    setNotice('')
    window.requestAnimationFrame(() => document.getElementById(next ? 'user-form-heading' : 'new-username')?.focus())
  }
  return <>
    <p className="page-description">管理组织内账号、角色与登录权限。需要审核的注册申请排在列表前方。角色、启停或密码变更后，该账号需要重新登录。</p>
    <p role="status" tabIndex={-1} id="user-notice">{notice}</p>
    <RegistrationSettingsPanel session={session} />
    <section className="panel" aria-labelledby="users-heading">
      <div className="section-heading"><h2 id="users-heading" tabIndex={-1}>用户列表</h2><div className="actions"><button type="button" disabled={query.loading} onClick={query.reload}>刷新用户</button>
        <button type="button" className="primary" disabled={saving} onClick={() => selectUser(null)}>新建用户</button></div></div>
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        <div className="table-scroll" role="region" aria-label="用户列表" tabIndex={0}><table className="data-table responsive-table"><thead><tr><th scope="col">用户名</th><th scope="col">角色</th><th scope="col">状态</th><th scope="col">创建时间</th><th scope="col">操作</th></tr></thead><tbody>
          {query.data.items.map(user => <tr key={user.id}><th scope="row" data-label="用户名">{user.username}{user.id === session.user.id ? '（本人）' : ''}</th><td data-label="角色">{roleNames[user.role]}</td><td data-label="状态"><span className="state" data-tone={user.registration_pending ? 'warning' : user.enabled ? 'success' : undefined}>{user.registration_pending ? '待审核' : user.enabled ? '启用' : '停用'}</span></td><td data-label="创建时间">{formatTime(user.created_at_us)}</td><td data-label="操作"><button type="button" disabled={saving} onClick={() => selectUser(user)}>{user.registration_pending ? '审核' : '编辑'} {user.username}</button></td></tr>)}
        </tbody></table></div>
        {query.data.items.length === 0 && <p>暂无用户。</p>}
        <Pagination offset={offset} count={query.data.items.length} hasMore={query.data.has_more} onPage={setOffset} />
      </>}
    </section>
    <UserForm key={editing ? editing.id + ':' + editing.row_version : 'new'} session={session} user={editing}
      pending={saving} setPending={setSaving} onDirty={() => { dirty.current = true }}
      onCancel={() => {
        dirty.current = false
        setEditing(null)
        window.requestAnimationFrame(() => document.getElementById('users-heading')?.focus())
      }} onSave={user => {
        dirty.current = false
        window.requestAnimationFrame(() => document.getElementById('user-notice')?.focus())
        setNotice(`${user.username} 已${editing ? '更新' : '创建'}。`)
        setEditing(null)
        query.reload()
        if (user.id === session.user.id) window.dispatchEvent(new Event(sessionCheck))
      }} />
  </>
}

function RegistrationSettingsPanel({ session }: { session: Session }) {
  const query = useAPI<RegistrationSettings>('/registration-settings')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !query.data) return
    const requireApproval = (event.currentTarget.elements.namedItem('require_approval') as HTMLInputElement).checked
    if (!requireApproval && query.data.require_approval && !window.confirm('关闭审核后，新注册用户可直接登录。确定继续？')) return
    setPending(true); setError(''); setNotice('')
    try {
      await requestAPI<RegistrationSettings>('/registration-settings', jsonRequest('PATCH', { require_approval: requireApproval, row_version: query.data.row_version }), session.csrf_token)
      setNotice(`注册审核已${requireApproval ? '开启' : '关闭'}。`)
      query.reload()
    } catch (failure) { setError(errorMessage(failure)) }
    finally { setPending(false) }
  }
  return <section className="panel" aria-labelledby="registration-settings-heading">
    <h2 id="registration-settings-heading">注册审核</h2>
    <QueryState {...query} retry={query.reload} />
    {query.data && <form key={query.data.row_version} onSubmit={submit} onChange={() => setNotice('')}>
      <div className="choice"><input id="registration-require-approval" name="require_approval" type="checkbox" defaultChecked={query.data.require_approval} disabled={pending} /><label htmlFor="registration-require-approval">新注册账号需要管理员审核后才能登录</label></div>
      <p className="muted">关闭后，访客选择的审计者或安全分析员账号将在注册时立即启用。已有待审核账号仍需逐一审核。</p>
      <button type="submit" disabled={pending}>{pending ? '正在保存…' : '保存审核设置'}</button>
      {error && <p className="error-message" role="alert">{error} <button type="button" disabled={pending} onClick={() => { setError(''); query.reload() }}>重新读取审核设置</button></p>}
      {notice && <p role="status">{notice}</p>}
    </form>}
  </section>
}

interface UserFormProps {
  session: Session
  user: ManagedUser | null
  pending: boolean
  setPending: (value: boolean) => void
  onDirty: () => void
  onCancel: () => void
  onSave: (user: ManagedUser) => void
}

function UserForm({ session, user, onCancel, onSave, pending, setPending, onDirty }: UserFormProps) {
  const [error, setError] = useState('')
  const summary = useRef<HTMLParagraphElement>(null)
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const values = new FormData(form)
    const password = String(values.get('password') ?? '')
    if ((!user || password) && ([...password].length < 12 || new TextEncoder().encode(password).length > 72)) {
      setError('密码至少 12 个字符且最多 72 个 UTF-8 字节。')
      window.requestAnimationFrame(() => summary.current?.focus())
      return
    }
    if (user?.enabled && !values.has('enabled') && !window.confirm('停用 ' + user.username + ' 将撤销其会话，确定继续？')) return
    const data = user ? { role: values.get('role'), enabled: values.get('enabled') === 'on', row_version: user.row_version, ...(password ? { password } : {}) }
      : { username: values.get('username'), role: values.get('role'), password }
    setPending(true); setError('')
    try {
      const saved = await requestAPI<ManagedUser>(user ? `/users/${user.id}` : '/users', jsonRequest(user ? 'PATCH' : 'POST', data), session.csrf_token)
      form.reset()
      onSave(saved)
    } catch (failure) { setError(errorMessage(failure)); window.requestAnimationFrame(() => summary.current?.focus()) }
    finally { setPending(false) }
  }
  return <section className="panel" aria-labelledby="user-form-heading">
    <h2 id="user-form-heading" tabIndex={-1}>{user ? `编辑 ${user.username}（版本 ${user.row_version}）` : '创建用户'}</h2>
    {user && <p>{user.registration_pending ? `这是访客申请的${roleNames[user.role]}账号。核对申请后勾选允许登录并保存；待审核期间不可调整角色。` : '并发修改冲突时保留当前输入。可先刷新用户列表核对最新状态，再点击对应“编辑”载入最新版本。提交前请核对角色和启用状态。'}</p>}
    <form className="business-form split" onChange={onDirty} inert={pending} aria-busy={pending} method="post" action="/api/v1/users" aria-labelledby="user-form-heading" onSubmit={submit}>
      {!user && <div className="field"><label htmlFor="new-username">用户名（必填）</label><input id="new-username" name="username" required pattern="[a-z0-9_]{3,32}" autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} aria-describedby="username-help" /><small id="username-help">3—32 位小写字母、数字或下划线。</small></div>}
      <fieldset><legend>角色（必填）</legend>{(Object.entries(roleNames) as [Role, string][]).map(([role, label]) => <div className="choice" key={role}><input id={`user-role-${role}`} name="role" type="radio" value={role} defaultChecked={role === (user?.role ?? 'analyst')} disabled={user?.registration_pending && role !== user.role} required /><label htmlFor={`user-role-${role}`}>{label}（{role}）</label></div>)}</fieldset>
      {user && <div className="choice"><input id="user-enabled" name="enabled" type="checkbox" defaultChecked={user.enabled} /><label htmlFor="user-enabled">允许该账号登录</label></div>}
      <div className="field"><label htmlFor="user-password">{user ? '重置密码（留空保留原密码）' : '初始密码（必填）'}</label><input id="user-password" name="password" type="password" autoComplete="new-password" required={!user} aria-describedby="password-help" /><small id="password-help">至少 12 个字符，最多 72 个 UTF-8 字节。请通过安全渠道告知成员。</small></div>
      <p className="error-message" role="alert" ref={summary} tabIndex={-1}>{error}</p>
      <div className="actions"><button type="submit" disabled={pending}>{pending ? '正在保存…' : user ? '保存用户' : '创建用户'}</button>{user && <button type="button" disabled={pending} onClick={onCancel}>取消编辑</button>}</div>
    </form>
  </section>
}
