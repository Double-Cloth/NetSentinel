import { SandboxDetail } from '../features/analysis/SandboxPanel'
import { useEffect, useState, type MouseEvent } from 'react'
import { RecentSources, SourceDetail, SourcesPanel } from '../features/sources/SourcesPanel'
import { HealthPanel } from '../features/overview/HealthPanel'
import { modules } from './modules'
import { DeliverySummary } from '../features/notifications/DeliverySummary'
import { NotificationsPanel } from '../features/notifications/NotificationsPanel'
import { settingsPath } from '../features/notifications/delivery'
import { MetricsPanel } from '../features/overview/MetricsPanel'
import { UsersPanel, roleNames } from '../features/users/UsersPanel'
import { AuditPanel } from '../features/audit/AuditPanel'
import type { Session } from '../shared/api/session'
import { DatasetsPanel } from '../features/datasets/DatasetsPanel'
import { DatasetDetail } from '../features/datasets/DatasetDetail'
import { RecentDatasets } from '../features/overview/RecentDatasets'
import { RuleEditor } from '../features/analysis/RuleEditor'
import { RuleHistory } from '../features/analysis/RuleHistory'
import { RulesPanel } from '../features/analysis/RulesPanel'
import { TasksPanel, TaskDetail } from '../features/analysis/TasksPanel'
import { AlertsPanel, AlertDetail, RecentAlerts } from '../features/analysis/AlertsPanel'

interface AppProps {
  session: Session
  logoutPending: boolean
  logoutError: string
  onLogout: () => void
}

export function App({ session, logoutPending, logoutError, onLogout }: AppProps) {
  const [url, setURL] = useState(window.location.pathname + window.location.search)
  const [path, search = ''] = url.split('?')
  const [menuOpen, setMenuOpen] = useState(false)
  const datasetID = /^\/datasets\/([^/]+)$/.exec(path)?.[1]
  const taskID = /^\/tasks\/([^/]+)$/.exec(path)?.[1]
  const alertID = /^\/alerts\/([^/]+)$/.exec(path)?.[1]
  const sourceID = /^\/settings\/sources\/([^/]+)$/.exec(path)?.[1]
  const sandboxID = /^\/rules\/sandbox\/([A-Za-z0-9_-]+)$/.exec(path)?.[1]
  const ruleEditID = /^\/rules\/([A-Za-z0-9_-]+)\/edit$/.exec(path)?.[1]
  const ruleVersion = /^\/rules\/([A-Za-z0-9_-]+)\/versions\/([1-9][0-9]*)$/.exec(path)
  const page = modules.find(item => item.path === path || (item.path === '/settings' && (path === settingsPath || path === '/settings/users' || path === '/settings/sources' || sourceID)) || (item.path === '/rules' && (sandboxID || ruleEditID || ruleVersion || path === '/rules/new')) || (item.path === '/datasets' && datasetID) || (item.path === '/tasks' && taskID) || (item.path === '/alerts' && alertID))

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

  return (
    <div className="app-shell">
      <a className="skip-link" href="#main">跳到主要内容</a>
      <header className="topbar">
        <a className="brand" href="/" onClick={event => navigate(event, '/')}>NetSentinel</a>
        <button className="menu-toggle" type="button" aria-expanded={menuOpen} aria-controls="navigation" onClick={() => setMenuOpen(value => !value)}>菜单</button>
        <div className="account-controls">
          <span className="account-name">{session.user.username} · {roleNames[session.user.role]}</span>
          <button type="button" disabled={logoutPending} onClick={onLogout}>{logoutPending ? '正在退出…' : '退出登录'}</button>
        </div>
      </header>
      <aside className={`sidebar ${menuOpen ? 'is-open' : ''}`}>
        <nav id="navigation" aria-label="主要导航">
          {modules.map(item => <a key={item.path} href={item.path} aria-current={page?.path === item.path ? 'page' : undefined} onClick={event => navigate(event, item.path)}>{item.label}</a>)}
        </nav>
      </aside>
      <main id="main">
        <div className="content">
          {logoutError && <p className="error-message" role="alert">{logoutError}</p>}
          <h1 id="page-heading" tabIndex={-1}>{page?.label ?? '页面不存在'}</h1>
          {path === '/' ? <>
            <p className="page-description">查看待处置告警，核对日志源是否按计划采集。{session.user.role === 'auditor' && '当前为只读访问。'}</p>
            <div className="overview-pair">
              <RecentAlerts search={search} onNavigate={navigate} />
              <RecentSources session={session} onNavigate={navigate} />
            </div>
            <DeliverySummary onNavigate={navigate} />
            <MetricsPanel search={search} go={go} onNavigate={navigate} />
            <div className="overview-pair">
              <RecentDatasets onNavigate={navigate} />
              <HealthPanel />
            </div>
          </> : taskID ? <TaskDetail key={taskID} id={taskID} session={session} onNavigate={navigate} go={go} /> : alertID ? <AlertDetail key={alertID} id={alertID} session={session} search={search} onNavigate={navigate} go={go} /> : path === '/tasks' ? <TasksPanel session={session} search={search} onNavigate={navigate} go={go} /> : path === '/alerts' ? <AlertsPanel session={session} search={search} onNavigate={navigate} go={go} /> : ruleVersion ? <RuleHistory key={ruleVersion[1]} id={ruleVersion[1]} version={ruleVersion[2]} search={search} onNavigate={navigate} go={go} /> :
            sandboxID && !ruleEditID ? <SandboxDetail key={sandboxID} id={sandboxID} session={session} onNavigate={navigate} /> : path === '/rules/new' || ruleEditID ? <RuleEditor key={path} id={ruleEditID} session={session} onNavigate={navigate} go={go} /> :
            path === '/rules' ? <RulesPanel session={session} search={search} onNavigate={navigate} go={go} /> : datasetID ? <DatasetDetail key={datasetID} id={datasetID} search={search} onNavigate={navigate} go={go} /> : path === '/datasets' ? <DatasetsPanel session={session} search={search} onNavigate={navigate} go={go} /> : sourceID ? <SourceDetail key={sourceID} session={session} id={sourceID} search={search} onNavigate={navigate} go={go} /> : path === '/settings/sources' ? <SourcesPanel session={session} onNavigate={navigate} go={go} /> : path === settingsPath ? <NotificationsPanel session={session} search={search} onNavigate={navigate} go={go} /> :
            page?.path === '/settings' ? <><p><a href={settingsPath} onClick={event => navigate(event, settingsPath)}>飞书通知与投递记录</a></p><p><a href="/settings/sources" onClick={event => navigate(event, '/settings/sources')}>日志源与采集设置</a></p><UsersPanel session={session} /></> : path === '/audit' ? <AuditPanel search={search} onSearch={value => {
            const target = `/audit${value ? `?${value}` : ''}`
            window.history.pushState(null, '', target)
            setURL(target)
          }} /> : page ? <section className="module-state" aria-labelledby="module-heading">
            <h2 id="module-heading">模块基础已建立</h2>
            <p>{page.current}</p><p className="muted">{page.next}</p>
            <a href="/" onClick={event => navigate(event, '/')}>返回工作台</a>
          </section> : <p>请通过侧导航访问项目页面。</p>}
        </div>
      </main>
    </div>
  )
}
