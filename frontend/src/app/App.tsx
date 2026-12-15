import { SandboxDetail } from '../features/analysis/SandboxPanel'
import { useEffect, useRef, useState, type MouseEvent } from 'react'
import { SourceDetail, SourcesPanel } from '../features/sources/SourcesPanel'
import { Brand, Icon } from '../shared/ui/Icon'
import { modules, settingsLinks } from './modules'
import { NotificationsPanel } from '../features/notifications/NotificationsPanel'
import { settingsPath } from '../features/notifications/delivery'
import { Overview } from '../features/overview/Overview'
import { UsersPanel, roleNames } from '../features/users/UsersPanel'
import { AuditPanel } from '../features/audit/AuditPanel'
import type { Session } from '../shared/api/session'
import { DatasetsPanel } from '../features/datasets/DatasetsPanel'
import { DatasetDetail } from '../features/datasets/DatasetDetail'
import { RuleEditor } from '../features/analysis/RuleEditor'
import { RuleHistory } from '../features/analysis/RuleHistory'
import { RulesPanel } from '../features/analysis/RulesPanel'
import { TasksPanel, TaskDetail } from '../features/analysis/TasksPanel'
import { AlertsPanel, AlertDetail } from '../features/analysis/AlertsPanel'

interface AppProps {
  session: Session
  logoutPending: boolean
  logoutError: string
  onLogout: () => void
}

export function App({ session, logoutPending, logoutError, onLogout }: AppProps) {
  const [url, setURL] = useState(window.location.pathname + window.location.search)
  const separator = url.indexOf('?')
  const path = separator === -1 ? url : url.slice(0, separator)
  const search = separator === -1 ? '' : url.slice(separator + 1)
  const [menuOpen, setMenuOpen] = useState(false)
  const menuButton = useRef<HTMLButtonElement>(null)
  const datasetID = /^\/datasets\/([^/]+)$/.exec(path)?.[1]
  const taskID = /^\/tasks\/([^/]+)$/.exec(path)?.[1]
  const alertID = /^\/alerts\/([^/]+)$/.exec(path)?.[1]
  const sourceID = /^\/settings\/sources\/([^/]+)$/.exec(path)?.[1]
  const sandboxID = /^\/rules\/sandbox\/([A-Za-z0-9_-]+)$/.exec(path)?.[1]
  const ruleEditID = /^\/rules\/([A-Za-z0-9_-]+)\/edit$/.exec(path)?.[1]
  const ruleVersion = /^\/rules\/([A-Za-z0-9_-]+)\/versions\/([1-9][0-9]*)$/.exec(path)
  const settingsTab = sourceID ? '/settings/sources' : path === '/settings/users' ? '/settings' : path
  const modulePath = settingsLinks.some(link => link.path === settingsTab) ? '/settings'
    : sandboxID || ruleEditID || ruleVersion || path === '/rules/new' ? '/rules'
    : datasetID ? '/datasets' : taskID ? '/tasks' : alertID ? '/alerts' : path
  const page = modules.find(item => item.path === modulePath)

  useEffect(() => {
    const update = () => { setURL(window.location.pathname + window.location.search); setMenuOpen(false) }
    window.addEventListener('popstate', update)
    return () => window.removeEventListener('popstate', update)
  }, [])

  useEffect(() => { document.title = `NetSentinel · ${page?.label ?? '页面不存在'}` }, [page])

  function navigate(event: MouseEvent<HTMLAnchorElement>, target: string) {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    const previousFocus = document.activeElement
    go(target)
    setMenuOpen(false)
    window.scrollTo(0, 0)
    window.requestAnimationFrame(() => {
      // 原文等深链接会主动定位到内容，保留目标页面已经设置的焦点。
      if (document.activeElement === previousFocus || document.activeElement === document.body) {
        document.getElementById('page-heading')?.focus()
      }
    })
  }

  function go(target: string) {
    window.history.pushState(null, '', target)
    setURL(target)
  }

  const navigation = { onNavigate: navigate, go }
  const props = { ...navigation, session, search }

  function renderPage() {
    if (path === '/') return <Overview {...props} />
    if (taskID) return <TaskDetail key={taskID} id={taskID} {...props} />
    if (alertID) return <AlertDetail key={alertID} id={alertID} {...props} />
    if (path === '/tasks') return <TasksPanel {...props} />
    if (path === '/alerts') return <AlertsPanel {...props} />
    if (ruleVersion) return <RuleHistory key={ruleVersion[1]} id={ruleVersion[1]} version={ruleVersion[2]} search={search} {...navigation} />
    if (sandboxID && !ruleEditID) return <SandboxDetail key={sandboxID} id={sandboxID} session={session} onNavigate={navigate} />
    if (path === '/rules/new' || ruleEditID) return <RuleEditor key={path} id={ruleEditID} session={session} {...navigation} />
    if (path === '/rules') return <RulesPanel {...props} />
    if (datasetID) return <DatasetDetail key={datasetID} id={datasetID} search={search} {...navigation} />
    if (path === '/datasets') return <DatasetsPanel {...props} />
    if (sourceID) return <SourceDetail key={sourceID} id={sourceID} {...props} />
    if (path === '/settings/sources') return <SourcesPanel session={session} {...navigation} />
    if (path === settingsPath) return <NotificationsPanel {...props} />
    if (page?.path === '/settings') return <UsersPanel session={session} />
    if (path === '/audit') return <AuditPanel search={search} onSearch={value => go(value ? '/audit?' + value : '/audit')} />
    return <p>请通过侧导航访问项目页面。</p>
  }

  return (
    <div className="app-shell" onKeyDown={event => {
      if (event.key === 'Escape' && menuOpen) {
        setMenuOpen(false)
        menuButton.current?.focus()
      }
    }}>
      <a className="skip-link" href="#main" onClick={() => setMenuOpen(false)}>跳到主要内容</a>
      <header className="sidebar">
        <div className="brand-row">
          <a href="/" onClick={event => navigate(event, '/')}><Brand /></a>
          <button className="menu-toggle" ref={menuButton} type="button" aria-expanded={menuOpen}
            aria-controls="navigation" onClick={() => setMenuOpen(value => !value)}>
            <Icon name={menuOpen ? 'close' : 'menu'} />菜单
          </button>
        </div>
        <div id="navigation" className={menuOpen ? 'is-open' : undefined}>
          <nav aria-label="主要导航">
            {modules.map(item => <a key={item.path} href={item.path} aria-current={page === item ? 'page' : undefined}
              onClick={event => navigate(event, item.path)}>
              <Icon name={item.icon} size={21} />{item.label}
            </a>)}
          </nav>
          <div className="account-controls">
            <span className="avatar" aria-hidden="true">{session.user.username[0].toUpperCase()}</span>
            <div><strong>{session.user.username}</strong><span>{roleNames[session.user.role]}</span></div>
            <button type="button" disabled={logoutPending} onClick={onLogout} title="退出登录"
              aria-label={logoutPending ? '正在退出…' : '退出登录'}><Icon name="logout" size={21} /></button>
          </div>
        </div>
      </header>
      <main id="main" tabIndex={-1}>
        <div className="content">
          {logoutError && <p className="error-message" role="alert">{logoutError}</p>}
          {path !== '/' && <h1 id="page-heading" tabIndex={-1}>{page?.label ?? '页面不存在'}</h1>}
          {page?.path === '/settings' && <nav className="view-links" aria-label="设置分类">
            {settingsLinks.map(item => <a key={item.path} href={item.path}
              aria-current={settingsTab === item.path ? 'page' : undefined}
              onClick={event => navigate(event, item.path)}>{item.label}</a>)}
          </nav>}
          {renderPage()}
        </div>
      </main>
    </div>
  )
}
