import { Icon } from '../../shared/ui/Icon'
import { settingsPath } from '../notifications/delivery'
import { actions, AuditResult, type AuditEntry } from '../audit/audit'
import { ResourceTable } from '../../shared/ui/ResourceTable'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { column } from '../../shared/ui/column'
import { Alert, Avatar, Modal, Tag, Button, Checkbox, Input, Radio, Empty } from 'antd'
import { useConfirm } from '../../shared/ui/useConfirm'
import { useRef, useState, type FormEvent } from 'react'
import { requestAPI, jsonRequest, errorMessage, useAPI, formatTime, sessionCheck, type Page } from '../../shared/api/business'
import { ApiError } from '../../shared/api/client'
import { reconcileUserEdit } from './userEdit'
import { roleNames, roleSummary, validPassword, type Session } from '../../shared/api/session'
import { CreateButton, QueryState, PageControls, RefreshButton } from '../../shared/ui/QueryState'

type Role = Session['user']['role']
interface ManagedUser { id: string; username: string; role: Role; enabled: boolean; registration_pending: boolean; row_version: number; created_at_us: number }
interface RegistrationSettings { require_approval: boolean; row_version: number }

type UsersProps = Pick<Navigation, 'go'> & { session: Session; search: string }

export function UsersPanel({ session, search, go, onSwitch, onNavigate }: UsersProps & Navigation & { onSwitch: () => void }) {
  if (session.permissions.includes('users.manage')) return <UserAdministration session={session} search={search} go={go} />

  const { user, permissions } = session
  const can = (permission: string) => permissions.includes(permission)
  const areas = [
    ['alerts', '告警处置', 'bell', '/alerts', '查看证据与处置历史', [
      ['alerts.claim', '认领告警'], ['alerts.act', '处置本人负责的告警']]],
    ['rules', '规则库', 'layers', '/rules', '查看已发布规则与历史版本', [
      ['rules.validate', '校验规则'], ['rules.sandbox', '沙箱试跑']]],
    ['tasks', '分析任务', 'task', '/tasks', '查看任务结果与规则快照', [
      ['tasks.create', '手动复核'], ['tasks.rerun', '重跑已结束任务']]],
    ['sources', '源主机', 'server', '/sources', '查看主机状态与采集记录', []],
    ['datasets', '数据集', 'database', '/datasets', '核对解析事件与日志原文', []],
    ['notifications', '通知投递', 'bell', settingsPath, '查看投递状态与失败原因', []],
    ['audit', '审计记录', 'audit', '/audit', '追溯操作与变更详情', []],
  ] as const
  return <>
    <section className="panel profile">
      <Avatar size={60}>{user.username[0].toUpperCase()}</Avatar>
      <div>
        <div className="actions"><strong>{user.username}</strong><Tag color="blue">{roleNames[user.role]}</Tag></div>
        <div className="muted">{roleSummary[user.role]}</div>
      </div>
      <Button icon={<Icon name="switch" size={16} />} onClick={onSwitch}>切换账号</Button>
    </section>
    <div className="profile-details">
      <section className="panel">
        <h2>我的权限</h2>
        {areas.map(([key, name, icon, href, read, write]) => {
          if (!can(key + '.read')) return null
          const allowed = write.filter(([permission]) => can(permission)).map(([, label]) => label)
          return <a key={key} className="permission-row" href={href} onClick={event => onNavigate(event, href)}>
            <Icon name={icon} />
            <span><strong>{name}</strong><small>{allowed.length ? allowed.join('、') : read}</small></span>
            {allowed.length ? <Tag color="blue">可操作</Tag> : <Tag>只读</Tag>}
            <Icon name="right" size={14} />
          </a>
        })}
      </section>
      {can('audit.read') && <MyActivity id={user.id} onNavigate={onNavigate} />}
    </div>
  </>
}

function MyActivity({ id, onNavigate }: Pick<Navigation, 'onNavigate'> & { id: string }) {
  const filter = '?actor_id=' + encodeURIComponent(id)
  const query = useAPI<Page<AuditEntry>>('/audit-logs' + filter + '&limit=6')
  const href = '/audit' + filter
  return <section className="panel">
    <div className="section-heading"><h2>最近操作</h2>
      <a href={href} onClick={event => onNavigate(event, href)}>全部记录<Icon name="arrow" size={14} /></a>
    </div>
    <QueryState {...query} />
    {query.data && (query.data.items.length ? <ol className="account-history">
      {query.data.items.map(entry => <li key={entry.id}>
        <div>{actions[entry.action] ?? entry.action}<small>{formatTime(entry.created_at_us).slice(0, 19)} 本地时间</small></div>
        <AuditResult result={entry.result} />
      </li>)}
    </ol> : <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无个人操作记录" />)}
  </section>
}

function UserAdministration({ session, search, go }: UsersProps) {
  const confirm = useConfirm()
  const params = new URLSearchParams(search)
  const query = useAPI<Page<ManagedUser>>('/users?' + params)
  const [dirty, setDirty] = useState(false)
  const [saving, setSaving] = useState(false)
  // undefined 表示编辑区关闭，null 对应新建用户。
  const [editing, setEditing] = useState<ManagedUser | null>()
  const [notice, setNotice] = useState('')
  function selectUser(next: ManagedUser | null) {
    setDirty(false)
    setEditing(next)
    setNotice('')
  }
  async function close() {
    if (saving || (dirty && !await confirm('将丢弃当前用户信息的修改。', '放弃修改'))) return
    setDirty(false)
    setEditing(undefined)
  }
  return <>
    <p className="page-description">管理组织内账号、角色与登录权限。需要审核的注册申请排在列表前方。角色、启停或密码变更后，该账号需要重新登录。</p>
    <p role="status" tabIndex={-1} id="user-notice">{notice}</p>
    <section className="panel" aria-labelledby="users-heading">
      <div className="section-heading"><h2 id="users-heading" tabIndex={-1}>用户列表</h2><div className="actions"><RefreshButton loading={query.loading} onClick={query.reload}>刷新用户</RefreshButton>
        <CreateButton disabled={saving} aria-haspopup="dialog" onClick={() => selectUser(null)}>新建用户</CreateButton></div></div>
      <FilterForm path="/settings" params={params} go={go} label="筛选账号" fields={[
        { name: 'q', label: '用户名或 ID' }, { name: 'role', label: '角色', options: roleNames },
        { name: 'status', label: '状态', options: { pending: '待审核', enabled: '启用', disabled: '停用' } },
      ]} />
      <QueryState {...query} />
      {query.data && <>
        {query.data.items.length ? <ResourceTable key={search} label="用户列表" items={query.data.items} identify={user => user.id}
            describe={user => user.username} reload={query.reload} disabled={saving || !!query.error || editing !== undefined}
            actions={user => <Button type="link" disabled={saving} aria-haspopup="dialog" onClick={() => selectUser(user)}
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
    <Modal centered open={editing !== undefined} getContainer=".ant-app" destroyOnHidden width={560} footer={null}
      title={editing ? (editing.registration_pending ? '审核账号' : '编辑账号') : '新建用户'}
      closable={!saving} onCancel={close}>
      {editing !== undefined && <UserForm session={session} user={editing}
        pending={saving} setPending={setSaving} dirty={dirty} onDirty={() => setDirty(true)} onReadLatest={setEditing}
        onCancel={close} onSave={user => {
          setDirty(false)
          setNotice(`${user.username} 已${editing ? '更新' : '创建'}。`)
          setEditing(undefined)
          query.reload()
          if (user.id === session.user.id) window.dispatchEvent(new Event(sessionCheck))
        }} />}
    </Modal>
    <RegistrationSettingsPanel session={session} />
  </>
}

function RegistrationSettingsPanel({ session }: { session: Session }) {
  const confirm = useConfirm()
  const query = useAPI<RegistrationSettings>('/registration-settings')
  const [editing, setEditing] = useState<RegistrationSettings>()
  const [reset, setReset] = useState(0)
  const changed = !!editing && editing.row_version !== query.data?.row_version
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  async function resetSettings() {
    if (pending || (editing && !await confirm('重新读取会丢弃尚未保存的审核设置。', '放弃修改'))) return
    setEditing(undefined)
    setError('')
    setReset(value => value + 1)
    query.reload()
  }
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || changed || query.error || !query.data) return
    const requireApproval = (event.currentTarget.elements.namedItem('require_approval') as HTMLInputElement).checked
    if (!requireApproval && query.data.require_approval && !await confirm('关闭审核后，新注册用户可直接登录。确定继续？', '关闭审核')) return
    setPending(true); setError(''); setNotice('')
    try {
      await requestAPI<RegistrationSettings>('/registration-settings', jsonRequest('PATCH', { require_approval: requireApproval, row_version: query.data.row_version }), session.csrf_token)
      setEditing(undefined)
      setNotice(`注册审核已${requireApproval ? '开启' : '关闭'}。`)
      query.reload()
    } catch (failure) { setError(errorMessage(failure)) }
    finally { setPending(false) }
  }
  return <section className="panel" aria-labelledby="registration-settings-heading">
    <h2 id="registration-settings-heading">注册审核</h2>
    <QueryState {...query} />
    {query.data && <form key={reset + ':' + (editing?.row_version ?? query.data.row_version)} data-unsaved={!!editing} onSubmit={submit}>
      {changed && <Alert type="warning" showIcon title="审核设置已变化，请核对最新设置。"
        action={<Button onClick={resetSettings}>重新读取审核设置</Button>} />}
      <Checkbox id="registration-require-approval" name="require_approval" defaultChecked={(editing ?? query.data).require_approval}
        disabled={pending} onChange={event => {
          setNotice('')
          setEditing(event.target.checked === query.data?.require_approval ? undefined : editing ?? query.data)
        }}>新注册账号需要管理员审核后才能登录</Checkbox>
      <p className="muted">关闭后，访客选择的审计者或安全分析员账号将在注册时立即启用。已有待审核账号仍需逐一审核。</p>
      <Button htmlType="submit" loading={pending} disabled={changed || !!query.error}>{pending ? '正在保存…' : '保存审核设置'}</Button>
      {error && <p className="error-message" role="alert">{error} <Button disabled={pending} onClick={resetSettings}>重新读取审核设置</Button></p>}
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
  onReadLatest: (user: ManagedUser) => void
}

function UserForm({ session, user: current, onCancel, onSave, onReadLatest, pending, setPending, dirty, onDirty }: UserFormProps) {
  const confirm = useConfirm()
  const [error, setError] = useState('')
  const summary = useRef<HTMLParagraphElement>(null)
  const [role, setRole] = useState<Role>(current?.role ?? 'analyst')
  const [enabled, setEnabled] = useState(current?.enabled ?? true)
  const [conflict, setConflict] = useState(false)
  const [reconciled, setReconciled] = useState(false)
  const [secret, setSecret] = useState('')
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending || conflict) return
    const form = event.currentTarget
    const values = new FormData(form)
    const password = String(values.get('password') ?? '')
    if ((!current || password) && !validPassword(password)) {
      setError('密码至少 12 个字符且最多 72 个 UTF-8 字节。')
      document.getElementById('user-password')?.focus()
      return
    }
    if (current) {
      const changes = [
        current.enabled !== values.has('enabled') && (current.enabled ? '停用账号' : '允许登录'),
        values.get('role') !== current.role && '修改角色',
        password && '重置密码',
      ].filter(Boolean)
      if (changes.length && !await confirm(current.username + ' 将' + changes.join('、') + '。已有会话将失效。', '保存用户', current.enabled)) return
    }
    const data = current ? { role: values.get('role'), enabled: values.get('enabled') === 'on', row_version: current.row_version, ...(password ? { password } : {}) }
      : { username: values.get('username'), role: values.get('role'), password }
    setPending(true); setError('')
    try {
      const saved = await requestAPI<ManagedUser>(current ? `/users/${current.id}` : '/users', jsonRequest(current ? 'PATCH' : 'POST', data), session.csrf_token)
      form.reset()
      onSave(saved)
    } catch (failure) {
      setError(errorMessage(failure))
      if (current && failure instanceof ApiError && failure.status === 409 && failure.code === 'VERSION_CONFLICT') setConflict(true)
      window.requestAnimationFrame(() => summary.current?.focus())
    }
    finally { setSecret(''); setPending(false) }
  }
  async function readLatest() {
    if (!current || pending) return
    setPending(true); setSecret(''); setError('')
    try {
      let offset = 0
      let latest: ManagedUser | undefined
      // 复用经过管理员授权的账号列表，并以完整 ID 核对结果，避免名称子串匹配。
      for (;;) {
        const query = new URLSearchParams({ q: current.id, limit: '100', offset: String(offset) })
        const page = await requestAPI<Page<ManagedUser>>('/users?' + query)
        latest = page.items.find(item => item.id === current.id)
        if (latest || !page.has_more) break
        offset += page.limit
      }
      if (!latest) throw new ApiError('账号已不存在，请取消编辑。', 404)
      const next = reconcileUserEdit(current, latest, { role, enabled })
      onReadLatest(latest)
      setRole(latest.registration_pending ? latest.role : next.role)
      setEnabled(next.enabled)
      setConflict(false); setReconciled(true)
    } catch (failure) {
      setError(errorMessage(failure))
      window.requestAnimationFrame(() => summary.current?.focus())
    } finally { setPending(false) }
  }

  return (
    <form data-unsaved={dirty} className="business-form user-editor" onChange={onDirty} inert={pending} aria-busy={pending}
      method="post" action="/api/v1/users" aria-label={current ? '编辑账号' : '新建用户'} onSubmit={submit}>
      {current && <div className="editor-identity">
        <Avatar size={42}>{current.username[0].toUpperCase()}</Avatar>
        <div><strong>{current.username}</strong><small>创建于 {formatTime(current.created_at_us).slice(0, 19)} 本地时间</small></div>
        <Tag color={current.registration_pending ? 'gold' : current.enabled ? 'green' : 'default'}>
          {current.registration_pending ? '待审核' : current.enabled ? '已启用' : '已停用'}
        </Tag>
      </div>}
      {current?.registration_pending && <Alert type="info" showIcon title="请核对申请角色，勾选允许登录后保存。审核期间不能更改角色。" />}
      {!current && <div className="field"><label htmlFor="new-username">用户名（必填）</label><Input id="new-username" name="username" required pattern="[a-z0-9_]{3,32}" autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} aria-describedby="username-help" /><small id="username-help">3—32 位小写字母、数字或下划线。</small></div>}
      <div className="field">
        <span id="role-label">账号角色</span>
        <Radio.Group className="role-options" aria-labelledby="role-label" name="role" value={role}
          onChange={event => setRole(event.target.value)}
          options={(Object.keys(roleNames) as Role[]).map(value => ({
            value, label: roleNames[value], disabled: current?.registration_pending && value !== current.role,
          }))} />
        <small>{roleSummary[role]}</small>
      </div>
      {current && <Checkbox id="user-enabled" name="enabled" checked={enabled} onChange={event => setEnabled(event.target.checked)}>允许该账号登录</Checkbox>}
      <div className="field"><label htmlFor="user-password">{current ? '重置密码（留空保留原密码）' : '初始密码（必填）'}</label><Input.Password value={secret} onChange={event => setSecret(event.target.value)} id="user-password" name="password" disabled={conflict} autoComplete="new-password" required={!current} aria-describedby="password-help" /><small id="password-help">至少 12 个字符，最多 72 个 UTF-8 字节。请通过安全渠道告知成员。</small></div>
      {conflict && <Alert type="warning" showIcon title="账号已更新，请先读取最新版本"
        description="将保留本次明确修改的角色和启停状态，其他字段采用服务器最新值。密码已清除，请核对后重新输入。"
        action={<Button disabled={pending} onClick={() => void readLatest()}>读取最新账号并核对</Button>} />}
      {reconciled && !conflict && current && <Alert type="info" showIcon title="已读取最新账号，请核对再保存"
        description={`当前服务器角色：${roleNames[current.role]}；账号状态：${current.registration_pending ? '待审核' : current.enabled ? '启用' : '停用'}；版本：${current.row_version}。表单保留本次明确修改的非敏感字段。`} />}
      <p className="error-message" role="alert" ref={summary} tabIndex={-1}>{error}</p>
      <div className="form-actions"><Button disabled={pending} onClick={onCancel}>{current ? '取消编辑' : '取消新建'}</Button><Button htmlType="submit" type="primary" disabled={conflict} loading={pending}>{pending ? '正在保存…' : current ? '保存用户' : '创建用户'}</Button></div>
    </form>
  )
}
