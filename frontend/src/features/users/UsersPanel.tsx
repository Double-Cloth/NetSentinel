import { ResourceTable } from '../../shared/ui/ResourceTable'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { column } from '../../shared/ui/column'
import { Alert, Button, Checkbox, Input, Radio, Empty } from 'antd'
import { useConfirm } from '../../shared/ui/useConfirm'
import { useRef, useState, type FormEvent } from 'react'
import { requestAPI, jsonRequest, errorMessage, useAPI, formatTime, sessionCheck, type Page } from '../../shared/api/business'
import { roleNames, validPassword, type Session } from '../../shared/api/session'
import { CreateButton, QueryState, PageControls, RefreshButton } from '../../shared/ui/QueryState'

type Role = Session['user']['role']
const roleSummary: Record<Role, string> = {
  admin: '管理账号、采集、规则与通知，可转派告警、删除记录和清除全部日志。',
  analyst: '可校验并试跑规则、创建复核任务、重跑快照、认领告警和处置本人负责的告警。',
  auditor: '只读访问日志原文、规则版本、任务、告警证据、处置历史、审计与投递记录。',
}
interface ManagedUser { id: string; username: string; role: Role; enabled: boolean; registration_pending: boolean; row_version: number; created_at_us: number }
interface RegistrationSettings { require_approval: boolean; row_version: number }

type UsersProps = Pick<Navigation, 'go'> & { session: Session; search: string }

export function UsersPanel({ session, search, go }: UsersProps) {
  if (!session.permissions.includes('users.manage')) return <section className="panel">
    <h2>当前账号</h2><p>{session.user.username} · {roleNames[session.user.role]}（{session.user.role}）</p>
    <p>{roleSummary[session.user.role]}</p>
  </section>
  return <UserAdministration session={session} search={search} go={go} />
}

function UserAdministration({ session, search, go }: UsersProps) {
  const confirm = useConfirm()
  const params = new URLSearchParams(search)
  const query = useAPI<Page<ManagedUser>>('/users?' + params, { retainOnRefresh: true })
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  // undefined 表示编辑区关闭，null 对应新建用户。
  const [editing, setEditing] = useState<ManagedUser | null>()
  const trigger = useRef<HTMLElement | null>(null)
  const [notice, setNotice] = useState('')
  async function selectUser(next: ManagedUser | null, button: HTMLElement) {
    if (saving) return
    if (editing === undefined || next?.id !== editing?.id || next?.row_version !== editing?.row_version) {
      if (dirty && !await confirm('放弃当前尚未保存的用户信息？', '放弃修改')) return
      setDirty(false)
      setEditing(next)
    }
    trigger.current = button
    setNotice('')
    window.requestAnimationFrame(() => document.getElementById(next ? 'user-form-heading' : 'new-username')?.focus())
  }
  return <>
    <p className="page-description">管理组织内账号、角色与登录权限。需要审核的注册申请排在列表前方。角色、启停或密码变更后，该账号需要重新登录。</p>
    <p role="status" tabIndex={-1} id="user-notice">{notice}</p>
    <section className="panel" aria-labelledby="users-heading">
      <div className="section-heading"><h2 id="users-heading" tabIndex={-1}>用户列表</h2><div className="actions"><RefreshButton loading={query.loading} onClick={query.reload}>刷新用户</RefreshButton>
        <CreateButton type={editing === undefined ? 'primary' : 'default'} disabled={saving} aria-expanded={editing === null} onClick={event => selectUser(null, event.currentTarget)}>新建用户</CreateButton></div></div>
      <FilterForm path="/settings" params={params} go={go} label="筛选账号" fields={[
        { name: 'q', label: '用户名或 ID' }, { name: 'role', label: '角色', options: roleNames },
        { name: 'status', label: '状态', options: { pending: '待审核', enabled: '启用', disabled: '停用' } },
      ]} />
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length ? <ResourceTable key={search} label="用户列表" items={query.data.items} identify={user => user.id}
            describe={user => user.username} reload={query.reload} disabled={saving || !!query.error || editing !== undefined}
            actions={user => <Button type="link" disabled={saving} aria-expanded={editing?.id === user.id} onClick={event => selectUser(user, event.currentTarget)}
              aria-label={(user.registration_pending ? '审核 ' : '编辑 ') + user.username}>{user.registration_pending ? '审核' : '编辑'}</Button>}
            commands={[true, false].map(enabled => ({
              label: enabled ? '启用账号' : '停用账号', danger: !enabled,
              impact: '变更登录权限，原会话将失效。本人和待审核账号不参与批量启停。',
              available: (user: ManagedUser) => !user.registration_pending && user.id !== session.user.id && user.enabled !== enabled,
              run: (user: ManagedUser) => requestAPI('/users/' + user.id, jsonRequest('PATCH', { row_version: user.row_version, enabled }), session.csrf_token),
            }))}
            columns={[
              { ...column('用户名'), rowScope: 'row',
                render: (_, user) => <>{user.username}{user.id === session.user.id ? '（本人）' : ''}</> },
              { ...column('角色'),
                render: (_, user) => roleNames[user.role] },
              { ...column('状态'),
                render: (_, user) => <span className="state" data-tone={user.registration_pending ? 'warning' : user.enabled ? 'success' : undefined}>{user.registration_pending ? '待审核' : user.enabled ? '启用' : '停用'}</span> },
              { ...column('创建时间'),
                render: (_, user) => formatTime(user.created_at_us) },
            ]} /> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的账号。" />}
        <PageControls page={query.data} onPage={value => go(pageURL('/settings', params, value))} />
      </>}
    </section>
    {editing !== undefined && <UserForm key={editing ? editing.id + ':' + editing.row_version : 'new'} session={session} user={editing}
      pending={saving} setPending={setSaving} dirty={dirty} onDirty={() => setDirty(true)}
      onCancel={async () => {
        if (dirty && !await confirm('将丢弃当前用户信息的修改。', '放弃修改')) return
        setDirty(false)
        setEditing(undefined)
        window.requestAnimationFrame(() => {
          const button = trigger.current
          if (button?.isConnected) button.focus()
          else document.getElementById('users-heading')?.focus()
        })
      }} onSave={user => {
        setDirty(false)
        window.requestAnimationFrame(() => document.getElementById('user-notice')?.focus())
        setNotice(`${user.username} 已${editing ? '更新' : '创建'}。`)
        setEditing(undefined)
        query.reload()
        if (user.id === session.user.id) window.dispatchEvent(new Event(sessionCheck))
      }} />}
    <RegistrationSettingsPanel session={session} />
  </>
}

function RegistrationSettingsPanel({ session }: { session: Session }) {
  const confirm = useConfirm()
  const query = useAPI<RegistrationSettings>('/registration-settings')
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || !query.data) return
    const requireApproval = (event.currentTarget.elements.namedItem('require_approval') as HTMLInputElement).checked
    if (!requireApproval && query.data.require_approval && !await confirm('关闭审核后，新注册用户可直接登录。确定继续？', '关闭审核')) return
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
      <Checkbox id="registration-require-approval" name="require_approval" defaultChecked={query.data.require_approval} disabled={pending}>新注册账号需要管理员审核后才能登录</Checkbox>
      <p className="muted">关闭后，访客选择的审计者或安全分析员账号将在注册时立即启用。已有待审核账号仍需逐一审核。</p>
      <Button htmlType="submit" loading={pending}>{pending ? '正在保存…' : '保存审核设置'}</Button>
      {error && <p className="error-message" role="alert">{error} <Button disabled={pending} onClick={() => { setError(''); query.reload() }}>重新读取审核设置</Button></p>}
      {notice && <Alert showIcon type="info" title={notice} />}
    </form>}
  </section>
}

interface UserFormProps {
  session: Session
  user: ManagedUser | null
  pending: boolean
  setPending: (value: boolean) => void
  dirty: boolean
  onDirty: () => void
  onCancel: () => void
  onSave: (user: ManagedUser) => void
}

function UserForm({ session, user, onCancel, onSave, pending, setPending, dirty, onDirty }: UserFormProps) {
  const confirm = useConfirm()
  const [error, setError] = useState('')
  const summary = useRef<HTMLParagraphElement>(null)
  const [secret, setSecret] = useState('')
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const values = new FormData(form)
    const password = String(values.get('password') ?? '')
    if ((!user || password) && !validPassword(password)) {
      setError('密码至少 12 个字符且最多 72 个 UTF-8 字节。')
      document.getElementById('user-password')?.focus()
      return
    }
    if (user) {
      const changes = [
        user.enabled !== values.has('enabled') && (user.enabled ? '停用账号' : '允许登录'),
        values.get('role') !== user.role && '修改角色',
        password && '重置密码',
      ].filter(Boolean)
      if (changes.length && !await confirm(user.username + ' 将' + changes.join('、') + '。已有会话将失效。', '保存用户', user.enabled)) return
    }
    const data = user ? { role: values.get('role'), enabled: values.get('enabled') === 'on', row_version: user.row_version, ...(password ? { password } : {}) }
      : { username: values.get('username'), role: values.get('role'), password }
    setPending(true); setError('')
    try {
      const saved = await requestAPI<ManagedUser>(user ? `/users/${user.id}` : '/users', jsonRequest(user ? 'PATCH' : 'POST', data), session.csrf_token)
      form.reset()
      onSave(saved)
    } catch (failure) { setError(errorMessage(failure)); window.requestAnimationFrame(() => summary.current?.focus()) }
    finally { setSecret(''); setPending(false) }
  }
  return <section className="panel" aria-labelledby="user-form-heading">
    <h2 id="user-form-heading" tabIndex={-1}>{user ? `编辑 ${user.username}（版本 ${user.row_version}）` : '创建用户'}</h2>
    {user && <p>{user.registration_pending ? `这是访客申请的${roleNames[user.role]}账号。核对申请后勾选允许登录并保存；待审核期间不可调整角色。` : '并发修改冲突时保留当前输入。可先刷新用户列表核对最新状态，再点击对应“编辑”载入最新版本。提交前请核对角色和启用状态。'}</p>}
    <form data-unsaved={dirty} className="business-form split" onChange={onDirty} inert={pending} aria-busy={pending} method="post" action="/api/v1/users" aria-labelledby="user-form-heading" onSubmit={submit}>
      {!user && <div className="field"><label htmlFor="new-username">用户名（必填）</label><Input id="new-username" name="username" required pattern="[a-z0-9_]{3,32}" autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} aria-describedby="username-help" /><small id="username-help">3—32 位小写字母、数字或下划线。</small></div>}
      <fieldset className="full"><legend>角色（必填）</legend><Radio.Group className="role-options" name="role" defaultValue={user?.role ?? 'analyst'}
        options={(Object.keys(roleNames) as Role[]).map(role => ({
          value: role, label: <>{roleNames[role]}（{role}）<small>{roleSummary[role]}</small></>, disabled: user?.registration_pending && role !== user.role,
        }))} /></fieldset>
      {user && <Checkbox id="user-enabled" name="enabled" defaultChecked={user.enabled}>允许该账号登录</Checkbox>}
      <div className="field"><label htmlFor="user-password">{user ? '重置密码（留空保留原密码）' : '初始密码（必填）'}</label><Input.Password value={secret} onChange={event => setSecret(event.target.value)} id="user-password" name="password" autoComplete="new-password" required={!user} aria-describedby="password-help" /><small id="password-help">至少 12 个字符，最多 72 个 UTF-8 字节。请通过安全渠道告知成员。</small></div>
      <p className="error-message" role="alert" ref={summary} tabIndex={-1}>{error}</p>
      <div className="form-actions"><Button disabled={pending} onClick={onCancel}>{user ? '取消编辑' : '取消新建'}</Button><Button htmlType="submit" type="primary" loading={pending}>{pending ? '正在保存…' : user ? '保存用户' : '创建用户'}</Button></div>
    </form>
  </section>
}
