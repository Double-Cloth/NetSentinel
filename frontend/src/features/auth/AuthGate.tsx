import { Alert, Avatar, Button, Form, Input, Modal, Radio } from 'antd'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { ThemeToggle } from '../../app/DesignProvider'
import { Brand, Icon } from '../../shared/ui/Icon'
import { dataChanged } from '../../shared/api/business'
import { accountHeader, ApiError, bindAccount, savedAccount, sessionExpired, sessionCheck } from '../../shared/api/client'
import { browserAccounts, requestSession, roleNames, selectAccount, validPassword, type Session } from '../../shared/api/session'
import { requestRegistration, type RegistrationRole, type RegistrationStatus } from '../../shared/api/registration'

const accountUpdates = 'netsentinel:account-updates'

function notifyAccount(id: string) {
  if (typeof BroadcastChannel === 'undefined') return
  const channel = new BroadcastChannel(accountUpdates)
  channel.postMessage(id)
  channel.close()
}

const App = lazy(async () => {
  try {
    const module = await import('../../app/App')
    return { default: module.App }
  } catch {
    return { default: () => <main className="panel">
      <p className="error-message" role="alert">工作台加载失败，请检查网络后重新加载。</p>
      <Button onClick={() => window.location.reload()}>重新加载</Button>
    </main> }
  }
})

type AuthState =
  | { phase: 'loading' | 'anonymous' }
  | { phase: 'error'; message: string }
  | { phase: 'authenticated'; session: Session; generation: number }

export function AuthGate() {
  const [state, setState] = useState<AuthState>({ phase: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const checking = useRef<AbortController | null>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [accounts, setAccounts] = useState<Session['user'][]>([])
  const [listRevision, setListRevision] = useState(0)
  const [dialog, setDialog] = useState<'choose' | 'add' | null>(null)
  const [registrationForm] = Form.useForm()
  const [loginForm] = Form.useForm<{ username: string; password: string }>()
  const [path, setPath] = useState(window.location.pathname)
  const [registrationDone, setRegistrationDone] = useState<RegistrationStatus | null>(null)

  useEffect(() => {
    const updatePath = () => {
      setPath(window.location.pathname)
      setError('')
      window.requestAnimationFrame(() => document.getElementById('sign-in-heading')?.focus())
    }
    window.addEventListener('popstate', updatePath)
    return () => window.removeEventListener('popstate', updatePath)
  }, [])

  function enter(session: Session, switching = false) {
    const same = state.phase === 'authenticated' && state.session.user.id === session.user.id &&
      state.session.csrf_token === session.csrf_token
    const generation = same ? state.generation : bindAccount(session.user.id)
    setDialog(null)
    setError('')
    if (switching) window.scrollTo(0, 0)
    // 认证页没有对应的业务模块，其余深链接保留路径和筛选条件。
    if (switching || window.location.pathname === '/login' || window.location.pathname === '/register') {
      window.history.replaceState(null, '', '/')
      setPath('/')
    }
    setState({ phase: 'authenticated', session, generation })
  }

  function navigate(target: '/login' | '/register') {
    if (pending) return
    window.history.pushState(null, '', target)
    setPath(target)
    setError('')
    window.requestAnimationFrame(() => document.getElementById('sign-in-heading')?.focus())
    if (target === '/register') setRegistrationDone(null)
  }

  useEffect(() => {
    const expired = () => {
      checking.current?.abort()
      bindAccount('')
      setDialog(null)
      setState({ phase: 'anonymous' })
      setError('会话已失效，请重新登录。')
      setAttempt(value => value + 1)
    }
    const check = () => setAttempt(value => value + 1)
    const channel = typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel(accountUpdates)
    if (channel) channel.onmessage = event => {
      if (pending) return
      if (event.data === savedAccount() || state.phase === 'anonymous') check()
      else if (dialog === 'choose') setListRevision(value => value + 1)
    }
    window.addEventListener(sessionExpired, expired)
    window.addEventListener(sessionCheck, check)
    return () => {
      channel?.close()
      window.removeEventListener(sessionExpired, expired)
      window.removeEventListener(sessionCheck, check)
    }
  }, [state.phase, dialog, pending])

  useEffect(() => {
    const controller = new AbortController()
    checking.current = controller
    const { signal } = controller
    async function restore() {
      const id = savedAccount()
      if (id) {
        try {
          const session = await selectAccount(id, signal)
          if (!signal.aborted) enter(session)
          return
        } catch (failure) {
          if (signal.aborted) return
          if (!(failure instanceof ApiError) || failure.status !== 401) throw failure
          bindAccount('')
          setDialog(null)
          setError('会话已失效，请重新登录。')
          setState({ phase: 'anonymous' })
        }
      }
      const users = await browserAccounts(signal)
      if (signal.aborted) return
      // 新标签页只有一个可用账号时直接进入。主动退出或会话失效后必须手动选择。
      if (id === null && users.length === 1 && window.location.pathname !== '/login') {
        const session = await selectAccount(users[0].id, signal)
        if (!signal.aborted) enter(session)
      } else {
        bindAccount('')
        setAccounts(users)
        setState({ phase: 'anonymous' })
      }
    }
    restore().catch((failure: ApiError) => {
      if (signal.aborted) return
      if (failure.status === 401) bindAccount('')
      setState(failure.status === 401 ? { phase: 'anonymous' } : { phase: 'error', message: failure.message })
    })
    return () => { controller.abort(); checking.current = null }
  }, [attempt])

  useEffect(() => {
    if (dialog !== 'choose') return
    const refresh = () => setListRevision(value => value + 1)
    window.addEventListener(dataChanged, refresh)
    const controller = new AbortController()
    browserAccounts(controller.signal).then(users => {
      if (!controller.signal.aborted) setAccounts(users)
    }, (failure: ApiError) => {
      if (!controller.signal.aborted) setError(failure.message)
    })
    return () => {
      controller.abort()
      window.removeEventListener(dataChanged, refresh)
    }
  }, [dialog, listRevision])

  useEffect(() => {
    if (state.phase !== 'authenticated') document.title = `NetSentinel · ${path === '/register' ? '注册申请' : '登录'}`
  }, [state.phase, path])

  async function register({ username, password, confirmation, role }: {
    username: string; password: string; confirmation: string; role: RegistrationRole
  }) {
    if (pending) return
    if (password !== confirmation) {
      registrationForm.focusField('confirmation')
      setError('两次输入的密码不一致。')
      return
    }
    if (!validPassword(password)) {
      registrationForm.focusField('password')
      setError('密码至少 12 个字符且最多 72 个 UTF-8 字节。')
      return
    }
    setPending(true)
    setError('')
    try {
      const status = await requestRegistration(username, password, role)
      setRegistrationDone(status)
    } catch (failure) {
      registrationForm.setFieldsValue({ password: '', confirmation: '' })
      window.requestAnimationFrame(() => registrationForm.focusField(failure instanceof ApiError && failure.code === 'USERNAME_TAKEN' ? 'username' : 'password'))
      setError(failure instanceof ApiError ? failure.message : '申请失败，请重试。')
    } finally {
      setPending(false)
    }
  }

  async function login(values: { username: string; password: string } | string) {
    if (pending) return
    setPending(true)
    setError('')
    try {
      checking.current?.abort()
      const session = typeof values === 'string' ? await selectAccount(values) : await requestSession('login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', [accountHeader]: 'new' },
        body: JSON.stringify(values),
      })
      if (typeof values !== 'string') notifyAccount(session.user.id)
      // 登录期间旧会话失效可能已触发一次账号列表重读。
      checking.current?.abort()
      enter(session, state.phase === 'authenticated' && state.session.user.id !== session.user.id)
    } catch (failure) {
      if (typeof values === 'string') {
        if (failure instanceof ApiError && failure.status === 401) setAccounts(current => current.filter(user => user.id !== values))
        setError(failure instanceof ApiError && failure.status === 401 ? '该账号已失效，请重新登录。' : '无法切换账号，请重试。')
      } else {
        setError(failure instanceof ApiError ? failure.message : '登录失败，请重试。')
        loginForm.setFieldValue('password', '')
        window.requestAnimationFrame(() => loginForm.focusField('password'))
      }
    } finally {
      setPending(false)
    }
  }

  async function logout(session: Session) {
    if (pending) return
    checking.current?.abort()
    setPending(true)
    setError('')
    try {
      await requestSession('logout', { method: 'POST', headers: { 'X-CSRF-Token': session.csrf_token, [accountHeader]: session.user.id } })
    } catch (failure) {
      if (!(failure instanceof ApiError) || failure.status !== 401) {
        setError(failure instanceof ApiError ? failure.message : '退出登录失败，请重试。')
        return
      }
    } finally {
      setPending(false)
    }
    bindAccount('')
    notifyAccount(session.user.id)
    setAccounts([])
    setState({ phase: 'loading' })
    setAttempt(value => value + 1)
  }

  const credentials = <Form form={loginForm} disabled={pending} clearOnDestroy layout="vertical" key="login" method="post" onFinish={login}>
    <Form.Item label="用户名" name="username">
      <Input name="username" size="large" prefix={<Icon name="user" />} placeholder="请输入用户名" autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} required />
    </Form.Item>
    <Form.Item label="密码" name="password">
      <Input.Password name="password" size="large" prefix={<Icon name="lock" />} placeholder="请输入密码" autoComplete="current-password" enterKeyHint="done" required />
    </Form.Item>
    <Button block htmlType="submit" type="primary" loading={pending}>{pending ? '正在登录…' : '登录'}</Button>
    {error && <Alert showIcon type="error" title={error} />}
  </Form>
  const choices = <div className="account-list">
    {accounts.map(user => {
      const current = state.phase === 'authenticated' && user.id === state.session.user.id
      return <button type="button" className="account-option" key={user.id} aria-current={current}
        disabled={current || pending} onClick={() => void login(user.id)}>
        <Avatar size={36}>{user.username[0].toUpperCase()}</Avatar>
        <span><strong>{user.username}</strong><small>{roleNames[user.role]}</small></span>
        {current ? <span>当前账号</span> : <Icon name="right" size={16} />}
      </button>
    })}
  </div>

  if (state.phase === 'authenticated') {
    const open = () => { setAccounts([state.session.user]); setError(''); setDialog('choose') }
    return <Suspense fallback={<p role="status">正在加载工作台…</p>}>
      <App key={state.generation} session={state.session} logoutPending={pending} logoutError={dialog ? '' : error}
        onSwitch={open} onLogout={() => void logout(state.session)} />
      <Modal centered open={!!dialog} getContainer=".ant-app" title={dialog === 'add' ? '登录其他账号' : '切换账号'}
        width={420} footer={null} destroyOnHidden closable={!pending} onCancel={() => {
          if (!pending) { setDialog(null); setError('') }
        }}>
        <p className="muted">仅切换当前标签页，其他账号会保持登录。</p>
        {dialog === 'add' ? <>
          {credentials}
          <Button type="link" block disabled={pending} onClick={open}>返回账号列表</Button>
        </> : <>
          {choices}
          {error && <Alert showIcon type="error" title={error} />}
          <Button block disabled={pending} icon={<Icon name="plus" size={16} />}
            onClick={() => { setError(''); setDialog('add') }}>登录其他账号</Button>
        </>}
      </Modal>
    </Suspense>
  }

  return (
    <main className="sign-in">
      <ThemeToggle />
      <div className="sign-in-art">
        <Brand />
        <p>日志分析与告警平台</p>
      </div>
      <section key={path} className="auth-content" aria-labelledby="sign-in-heading">
        <h1 id="sign-in-heading" tabIndex={-1}>{path === '/register' ? '申请账号' : '登录'}</h1>
        {state.phase === 'loading' && <p role="status">正在检查会话…</p>}
        {state.phase === 'error' && <>
          <p className="error-message" role="alert">{state.message}</p>
          <Button onClick={() => { setState({ phase: 'loading' }); setAttempt(value => value + 1) }}>重试</Button>
        </>}
        {state.phase === 'anonymous' && path === '/register' && (registrationDone ? <>
          <p role="status" className="stage-note">{registrationDone === 'active' ? '注册成功，账号已启用，可以登录。' : '申请已提交，账号将在管理员审核启用后可登录。'}</p>
          <a className="auth-link" href="/login" onClick={event => { event.preventDefault(); navigate('/login') }}>返回登录</a>
        </> : <>
          <p className="muted">若已开启审核，请在管理员批准后登录。</p>
          <Form form={registrationForm} clearOnDestroy layout="vertical" key="registration" disabled={pending} method="post" onFinish={register}
            initialValues={{ role: 'auditor' }} requiredMark={false}>
            <Form.Item name="username" label="用户名" extra="3—32 位小写字母、数字或下划线。">
              <Input name="username" pattern="[a-z0-9_]{3,32}" minLength={3} maxLength={32} autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} required />
            </Form.Item>
            <Form.Item name="role" label="申请角色">
              <Radio.Group name="role" options={[
                { value: 'auditor', label: '审计者' }, { value: 'analyst', label: '安全分析员' },
              ]} />
            </Form.Item>
            <Form.Item name="password" label="密码" extra="至少 12 个字符，最多 72 个 UTF-8 字节。">
              <Input.Password name="password" autoComplete="new-password" minLength={12} required />
            </Form.Item>
            <Form.Item name="confirmation" label="确认密码">
              <Input.Password name="confirmation" autoComplete="new-password" required />
            </Form.Item>
            <Button block htmlType="submit" type="primary" loading={pending}>{pending ? '正在提交…' : '提交申请'}</Button>
            {error && <Alert showIcon type="error" title={error} />}
          </Form>
          {!pending && <a className="auth-link" href="/login" onClick={event => { event.preventDefault(); navigate('/login') }}>已有账号？返回登录</a>}
        </>)}
        {state.phase === 'anonymous' && path !== '/register' && (
          <>
            {accounts.length > 0 && <>{choices}<p className="account-divider">或登录其他账号</p></>}
            {credentials}
          </>
        )}
        {state.phase === 'anonymous' && path !== '/register' && !pending && <p className="auth-link">还没有账号？ <a href="/register" onClick={event => { event.preventDefault(); navigate('/register') }}>申请新账号</a></p>}
      </section>
    </main>
  )
}
