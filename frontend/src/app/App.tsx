import { Alert, Avatar, Button, Menu } from 'antd'
import { useMedia } from './DesignProvider'
import { SandboxDetail } from '../features/analysis/SandboxPanel'
import { lazy, useEffect, useRef, useState, type MouseEvent } from 'react'
import { SourceDetail, SourcesPanel } from '../features/sources/SourcesPanel'
import { Brand, Icon } from '../shared/ui/Icon'
import { detailReturn, modules, settingsLinks } from './modules'
import { NotificationsPanel } from '../features/notifications/NotificationsPanel'
import { settingsPath } from '../features/notifications/delivery'
import { Overview } from '../features/overview/Overview'
import { UsersPanel, roleNames } from '../features/users/UsersPanel'
import { AuditPanel } from '../features/audit/AuditPanel'
import type { Session } from '../shared/api/session'
import { DatasetDetail } from '../features/datasets/DatasetDetail'
import { RuleEditor } from '../features/analysis/RuleEditor'
import { RuleHistory } from '../features/analysis/RuleHistory'
import { RulesPanel } from '../features/analysis/RulesPanel'
import { TasksPanel, TaskDetail } from '../features/analysis/TasksPanel'
import { AlertsPanel, AlertDetail } from '../features/analysis/AlertsPanel'

const DatasetsPanel = lazy(() => import('../features/datasets/DatasetsPanel')
  .then(module => ({ default: module.DatasetsPanel }))
  .catch(() => ({ default: () => <Alert showIcon type="error" title="数据集页面加载失败"
    action={<Button onClick={() => window.location.reload()}>重新加载</Button>} /> })))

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
  const compact = useMedia('(max-width: 1160px)')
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

  const title = datasetID ? '数据集详情' : taskID ? '任务详情' : alertID ? '告警详情' : sourceID ? '日志源详情'
    : ruleVersion ? '规则版本' : ruleEditID ? '编辑规则' : sandboxID ? '试跑结果' : path === '/rules/new' ? '新建规则'
    : page?.label ?? '页面不存在'
  const can = (permission: string) => session.permissions.includes(permission)
  const shortcut = path === '/datasets' && can('datasets.import') ? ['upload-heading', '补录授权日志']
    : path === '/tasks' && can('tasks.create') ? ['create-task-heading', '手动复核']
    : undefined
  const isDetail = !!(datasetID || taskID || alertID || sourceID || ruleVersion || sandboxID || ruleEditID || path === '/rules/new')
  const parent = sourceID ? '/settings/sources' : modulePath
  const back = isDetail && detailReturn(parent, window.history.state?.from, search)

  useEffect(() => { document.title = `NetSentinel · ${title}` }, [title])

  function navigate(event: MouseEvent<HTMLElement>, target: string) {
    if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
    event.preventDefault()
    go(target, true)
    setMenuOpen(false)
  }

  function go(target: string, link = false) {
    const next = target.split('?')[0]
    const samePage = next === path
    if (target !== url) {
      // 列表上下文只跟随当前历史项，避免把导航信息传给业务接口。
      const from = samePage || (isDetail && next.startsWith(parent + '/')) ? window.history.state?.from : url
      window.history.pushState({ from }, '', target)
      setURL(target)
    }
    if (samePage && !link) return
    const previousFocus = document.activeElement
    window.scrollTo(0, 0)
    window.requestAnimationFrame(() => {
      // 原文等深链接会主动定位到内容，保留目标页面已经设置的焦点。
      if (document.activeElement === previousFocus || document.activeElement === document.body) {
        document.getElementById('page-heading')?.focus()
      }
    })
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
    if (datasetID) return <DatasetDetail key={datasetID} id={datasetID} {...props} />
    if (path === '/datasets') return <DatasetsPanel {...props} />
    if (sourceID) return <SourceDetail key={sourceID} id={sourceID} {...props} />
    if (path === '/settings/sources') return <SourcesPanel session={session} {...navigation} />
    if (path === settingsPath) return <NotificationsPanel {...props} />
    if (page?.path === '/settings') return <UsersPanel session={session} />
    if (path === '/audit') return <AuditPanel search={search} onSearch={value => go(value ? '/audit?' + value : '/audit')} />
    return <section className="panel"><p>此地址没有对应的页面，请检查链接。</p>
      <a href="/" onClick={event => navigate(event, '/')}>返回工作台</a></section>
  }

  return (
    <div className="app-shell" onKeyDown={event => {
      if (event.key === 'Escape' && menuOpen) {
        setMenuOpen(false)
        menuButton.current?.focus()
      }
    }}>
      <a className="skip-link" href="#main" onClick={() => setMenuOpen(false)}>跳到主要内容</a>
      <header className="masthead"><div className="topbar">
        <div className="brand-row">
          <a href="/" onClick={event => navigate(event, '/')}><Brand /></a>
          <Button ghost className="menu-toggle" ref={menuButton} aria-expanded={menuOpen}
            aria-controls="navigation" onClick={() => setMenuOpen(value => !value)}>
            <Icon name={menuOpen ? 'close' : 'menu'} />菜单
          </Button>
        </div>
        <div id="navigation" className={menuOpen ? 'is-open' : undefined}>
          <nav aria-label="主要导航">
            <Menu mode={compact ? 'inline' : 'horizontal'} theme="dark" selectedKeys={page ? [page.path] : []}
              items={modules.map(item => ({
                key: item.path,
                label: <a className="nav-link" href={item.path} aria-current={page === item ? 'page' : undefined}
                  onClick={event => navigate(event, item.path)}><Icon name={item.icon} size={18} />{item.label}</a>,
              }))} />
          </nav>
          <div className="account-controls">
            <Avatar className="avatar">{session.user.username[0].toUpperCase()}</Avatar>
            <div><strong>{session.user.username}</strong><span>{roleNames[session.user.role]}</span></div>
            <Button ghost loading={logoutPending} onClick={onLogout} title="退出登录"
              aria-label={logoutPending ? '正在退出…' : '退出登录'}><Icon name="logout" />退出</Button>
          </div>
        </div>
      </div></header>
      <main id="main" tabIndex={-1}>
        <div key={modulePath} className="content">
          {logoutError && <Alert type="error" showIcon title={logoutError} />}
          {back && <a className="back-link" href={back.href} onClick={event => navigate(event, back.href)}>
            <Icon name="arrow" size={16} />返回{back.label}
          </a>}
          {path !== '/' && <div className="page-heading">
            <h1 id="page-heading" tabIndex={-1}>{title}</h1>
            {shortcut && <Button type="primary" onClick={() => {
              const heading = document.getElementById(shortcut[0])
              heading?.focus({ preventScroll: true })
              heading?.scrollIntoView({ block: 'start' })
            }}><Icon name="plus" />{shortcut[1]}</Button>}
            {path === '/rules' && can('rules.validate') && <Button type="primary" href="/rules/new" onClick={event => navigate(event, '/rules/new')}>
              <Icon name="plus" />{can('rules.draft') ? '新建草稿' : '校验并试跑'}
            </Button>}
          </div>}
          {page?.path === '/settings' && <nav className="view-links settings-nav" aria-label="设置分类">
            {settingsLinks.map(item => <a key={item.path} href={item.path} aria-label={item.label}
              aria-current={settingsTab === item.path ? 'page' : undefined}
              onClick={event => navigate(event, item.path)}><Icon name={item.icon} size={17} /><span className="wide-label">{item.label}</span><span className="short-label">{item.short}</span></a>)}
          </nav>}
          {renderPage()}
        </div>
      </main>
    </div>
  )
}
