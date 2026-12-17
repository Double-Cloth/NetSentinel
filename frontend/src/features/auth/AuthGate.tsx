import { lazy, Suspense, useEffect, useRef, useState, type ComponentProps, type FormEvent } from 'react'
import { Brand, Icon } from '../../shared/ui/Icon'
import { ApiError, sessionExpired, sessionCheck } from '../../shared/api/client'
import { requestSession, type Session } from '../../shared/api/session'
import { requestRegistration, type RegistrationRole, type RegistrationStatus } from '../../shared/api/registration'

const App = lazy(async () => {
  try {
    const module = await import('../../app/App')
    return { default: module.App }
  } catch {
    return { default: () => <main className="panel">
      <p className="error-message" role="alert">工作台加载失败，请检查网络后重新加载。</p>
      <button type="button" onClick={() => window.location.reload()}>重新加载</button>
    </main> }
  }
})

function PasswordField(props: ComponentProps<'input'>) {
  const [visible, setVisible] = useState(false)
  return <div className="password-control">
    <input {...props} type={visible ? 'text' : 'password'} spellCheck={false} autoCapitalize="none" autoCorrect="off" />
    <button type="button" aria-controls={props.id} aria-label={visible ? '隐藏密码' : '显示密码'}
      onClick={() => setVisible(value => !value)}><Icon name={visible ? 'hidden' : 'eye'} /></button>
  </div>
}

type AuthState =
  | { phase: 'loading' | 'anonymous' }
  | { phase: 'error'; message: string }
  | { phase: 'authenticated'; session: Session }

export function AuthGate() {
  const [state, setState] = useState<AuthState>({ phase: 'loading' })
  const [attempt, setAttempt] = useState(0)
  const checking = useRef<AbortController | null>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState('')
  const [path, setPath] = useState(window.location.pathname)
  const [registrationDone, setRegistrationDone] = useState<RegistrationStatus | null>(null)

  useEffect(() => {
    const updatePath = () => {
      setPath(window.location.pathname)
      setError('')
    }
    window.addEventListener('popstate', updatePath)
    return () => window.removeEventListener('popstate', updatePath)
  }, [])

  function enter(session: Session) {
    // 认证页没有对应的业务模块，其余深链接保留路径和筛选条件。
    if (window.location.pathname === '/login' || window.location.pathname === '/register') {
      window.history.replaceState(null, '', '/')
      setPath('/')
    }
    setState({ phase: 'authenticated', session })
  }

  function navigate(target: '/login' | '/register') {
    window.history.pushState(null, '', target)
    setPath(target)
    setError('')
    window.requestAnimationFrame(() => document.getElementById('sign-in-heading')?.focus())
    if (target === '/register') setRegistrationDone(null)
  }

  useEffect(() => {
    const expired = () => { checking.current?.abort(); setState({ phase: 'anonymous' }); setError('会话已失效，请重新登录。') }
    const check = () => setAttempt(value => value + 1)
    window.addEventListener(sessionExpired, expired)
    window.addEventListener(sessionCheck, check)
    return () => { window.removeEventListener(sessionExpired, expired); window.removeEventListener(sessionCheck, check) }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    checking.current = controller
    requestSession('me', { signal: controller.signal }).then(
      session => { if (!controller.signal.aborted) enter(session) },
      (failure: ApiError) => {
        if (controller.signal.aborted) return
        setState(failure.status === 401 ? { phase: 'anonymous' } : { phase: 'error', message: failure.message })
      },
    )
    return () => { controller.abort(); checking.current = null }
  }, [attempt])

  useEffect(() => {
    if (state.phase !== 'authenticated') document.title = `NetSentinel · ${path === '/register' ? '注册申请' : '登录'}`
  }, [state.phase, path])

  async function register(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const values = new FormData(form)
    const username = String(values.get('username') ?? '')
    const password = String(values.get('password') ?? '')
    const confirmation = String(values.get('confirmation') ?? '')
    const role = String(values.get('role') ?? '') as RegistrationRole
    if (password !== confirmation) {
      setError('两次输入的密码不一致。')
      return
    }
    if ([...password].length < 12 || new TextEncoder().encode(password).length > 72) {
      setError('密码至少 12 个字符且最多 72 个 UTF-8 字节。')
      return
    }
    setPending(true)
    setError('')
    try {
      const status = await requestRegistration(username, password, role)
      form.reset()
      setRegistrationDone(status)
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : '申请失败，请重试。')
    } finally {
      setPending(false)
    }
  }

  async function login(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (pending) return
    const form = event.currentTarget
    const values = new FormData(form)
    const password = form.elements.namedItem('password')
    setPending(true)
    setError('')
    try {
      const session = await requestSession('login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username: values.get('username'), password: values.get('password') }),
      })
      enter(session)
    } catch (failure) {
      setError(failure instanceof ApiError ? failure.message : '登录失败，请重试。')
      if (password instanceof HTMLInputElement) {
        password.value = ''
        form.querySelector<HTMLInputElement>('#password')?.focus()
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
      await requestSession('logout', { method: 'POST', headers: { 'X-CSRF-Token': session.csrf_token } })
      setState({ phase: 'anonymous' })
    } catch (failure) {
      if (failure instanceof ApiError && failure.status === 401) {
        setState({ phase: 'anonymous' })
      } else {
        setError(failure instanceof ApiError ? failure.message : '退出登录失败，请重试。')
      }
    } finally {
      setPending(false)
    }
  }

  if (state.phase === 'authenticated') {
    return <Suspense fallback={<p role="status">正在加载工作台…</p>}>
      <App key={state.session.user.id} session={state.session} logoutPending={pending} logoutError={error} onLogout={() => void logout(state.session)} />
    </Suspense>
  }

  return (
    <main className="sign-in">
      <div className="sign-in-art">
        <Brand />
        <p>日志分析与告警平台</p>
      </div>
      <section className="auth-content" aria-labelledby="sign-in-heading">
        <h1 id="sign-in-heading" tabIndex={-1}>{path === '/register' ? '申请账号' : '登录'}</h1>
        {state.phase === 'loading' && <p role="status">正在检查会话…</p>}
        {state.phase === 'error' && <>
          <p className="error-message" role="alert">{state.message}</p>
          <button type="button" onClick={() => { setState({ phase: 'loading' }); setAttempt(value => value + 1) }}>重试</button>
        </>}
        {state.phase === 'anonymous' && path === '/register' && (registrationDone ? <>
          <p role="status" className="stage-note">{registrationDone === 'active' ? '注册成功，账号已启用，可以登录。' : '申请已提交，账号将在管理员审核启用后可登录。'}</p>
          <a className="auth-link" href="/login" onClick={event => { event.preventDefault(); navigate('/login') }}>返回登录</a>
        </> : <>
          <p className="muted">若已开启审核，请在管理员批准后登录。</p>
          <form key="registration" className="sign-in-form" method="post" onSubmit={register}>
            <label htmlFor="register-username">用户名</label>
            <input id="register-username" name="username" pattern="[a-z0-9_]{3,32}" minLength={3} maxLength={32} autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} required aria-describedby="register-username-help" />
            <small id="register-username-help">3—32 位小写字母、数字或下划线。</small>
            <fieldset><legend>申请角色（必填）</legend>
              <div className="choice"><input id="register-role-auditor" name="role" type="radio" value="auditor" defaultChecked required /><label htmlFor="register-role-auditor">审计者</label></div>
              <div className="choice"><input id="register-role-analyst" name="role" type="radio" value="analyst" required /><label htmlFor="register-role-analyst">安全分析员</label></div>
            </fieldset>
            <label htmlFor="register-password">密码</label>
            <PasswordField id="register-password" name="password" autoComplete="new-password" minLength={12} required aria-describedby="register-password-help" />
            <small id="register-password-help">至少 12 个字符，最多 72 个 UTF-8 字节。</small>
            <label htmlFor="register-confirmation">确认密码</label>
            <PasswordField id="register-confirmation" name="confirmation" autoComplete="new-password" required />
            <button type="submit" disabled={pending}>{pending ? '正在提交…' : '提交申请'}</button>
            {error && <p className="error-message" role="alert">{error}</p>}
          </form>
          {!pending && <a className="auth-link" href="/login" onClick={event => { event.preventDefault(); navigate('/login') }}>已有账号？返回登录</a>}
        </>)}
        {state.phase === 'anonymous' && path !== '/register' && (
          <form key="login" className="sign-in-form" method="post" onSubmit={login}>
            <label htmlFor="username">用户名</label>
            <input id="username" name="username" placeholder="请输入用户名" autoComplete="username" autoCapitalize="none" autoCorrect="off" spellCheck={false} required />
            <label htmlFor="password">密码</label>
            <PasswordField id="password" name="password" placeholder="请输入密码" autoComplete="current-password" enterKeyHint="done" required />
            <button type="submit" disabled={pending}>{pending ? '正在登录…' : <>登录<Icon name="arrow" /></>}</button>
            <p className="error-message" role="alert">{error}</p>
          </form>
        )}
        {state.phase === 'anonymous' && path !== '/register' && !pending && <p className="auth-link">还没有账号？ <a href="/register" onClick={event => { event.preventDefault(); navigate('/register') }}>申请新账号</a></p>}
      </section>
    </main>
  )
}
