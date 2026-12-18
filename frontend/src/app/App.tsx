import { lazy, Suspense, useRef } from 'react'
import { Alert, Avatar, Button, Menu } from 'antd'
import { useMedia } from './DesignProvider'
import { useNavigation } from './useNavigation'
import { CreateButton } from '../shared/ui/QueryState'
import { Brand, Icon } from '../shared/ui/Icon'
import { modules, settingsLinks } from './modules'
import type { Session } from '../shared/api/session'
import { Overview } from '../features/overview/Overview'
import { roleNames } from '../shared/api/session'
import { SourceDetail, SourcesPanel } from '../features/sources/SourcesPanel'
import { NotificationsPanel } from '../features/notifications/NotificationsPanel'
import { settingsPath } from '../features/notifications/delivery'
import { AlertsPanel, AlertDetail } from '../features/analysis/AlertsPanel'
import { SandboxDetail } from '../features/analysis/SandboxPanel'

const DatasetsPanel = lazy(() => import('../features/datasets/DatasetsPanel')
  .then(module => ({ default: module.DatasetsPanel })).catch(pageFailure))
const DatasetDetail = lazy(() => import('../features/datasets/DatasetDetail')
  .then(module => ({ default: module.DatasetDetail })).catch(pageFailure))
const LogDataPanel = lazy(() => import('../features/datasets/LogDataPanel')
  .then(module => ({ default: module.LogDataPanel })).catch(pageFailure))
const AuditPanel = lazy(() => import('../features/audit/AuditPanel')
  .then(module => ({ default: module.AuditPanel })).catch(pageFailure))
const UsersPanel = lazy(() => import('../features/users/UsersPanel')
  .then(module => ({ default: module.UsersPanel })).catch(pageFailure))
const RuleEditor = lazy(() => import('../features/analysis/RuleEditor')
  .then(module => ({ default: module.RuleEditor })).catch(pageFailure))
const RuleHistory = lazy(() => import('../features/analysis/RuleHistory')
  .then(module => ({ default: module.RuleHistory })).catch(pageFailure))
const RulesPanel = lazy(() => import('../features/analysis/RulesPanel')
  .then(module => ({ default: module.RulesPanel })).catch(pageFailure))
const TasksPanel = lazy(() => import('../features/analysis/TasksPanel')
  .then(module => ({ default: module.TasksPanel })).catch(pageFailure))
const TaskDetail = lazy(() => import('../features/analysis/TasksPanel')
  .then(module => ({ default: module.TaskDetail })).catch(pageFailure))

function pageFailure() {
  return { default: () => <Alert showIcon type="error" title="页面加载失败，请检查网络后重试。"
    action={<Button onClick={() => window.location.reload()}>重新加载</Button>} /> }
}

interface AppProps {
  session: Session
  logoutPending: boolean
  logoutError: string
  onLogout: () => void
}

export function App({ session, logoutPending, logoutError, onLogout }: AppProps) {
  const { route, back, onNavigate: navigate, go, menuOpen, setMenuOpen, leave } = useNavigation()
  const { page, path, search, title, kind, id, version } = route
  const compact = useMedia('(max-width: 1160px)')
  const menuButton = useRef<HTMLButtonElement>(null)
  const can = (permission: string) => session.permissions.includes(permission)
  const canPurge = session.user.role === 'admin' && can('datasets.purge')
  const shortcut = path === '/datasets' && can('datasets.import') ? ['upload-heading', '补录授权日志']
    : path === '/tasks' && can('tasks.create') ? ['create-task-heading', '手动复核']
    : undefined
  const navigation = { onNavigate: navigate, go }
  const props = { ...navigation, session, search }

  function renderPage() {
    if (!route.valid && page) return <Alert type="error" showIcon title="地址中的条件无效或重复，请清除后重新查询。"
      action={<Button onClick={() => go(path)}>清除筛选</Button>} />
    switch (kind) {
      case '/': return <Overview {...props} />
      case 'task': return <TaskDetail key={id} id={id!} {...props} />
      case 'alert': return <AlertDetail key={id} id={id!} {...props} />
      case '/tasks': return <TasksPanel {...props} />
      case '/alerts': return <AlertsPanel {...props} />
      case 'version': return <RuleHistory key={id} id={id!} version={version!} search={search} {...navigation} />
      case 'sandbox': return <SandboxDetail key={id} id={id!} session={session} onNavigate={navigate} />
      case 'new':
      case 'edit': return <RuleEditor key={path} id={id} session={session} {...navigation} />
      case '/rules': return <RulesPanel {...props} />
      case 'dataset': return <DatasetDetail key={id} id={id!} {...props} />
      case '/datasets': return <DatasetsPanel {...props} />
      case 'source': return <SourceDetail key={id} id={id!} {...props} />
      case '/sources': return <SourcesPanel {...props} />
      case settingsPath: return <NotificationsPanel {...props} />
      case '/settings/logs': return canPurge ? <LogDataPanel session={session} />
        : <Alert showIcon type="error" title="仅管理员可以管理平台日志数据。" />
      case '/settings': return <UsersPanel {...props} />
      case '/audit': return <AuditPanel search={search} go={go} />
      default: return <section className="panel"><p>此地址没有对应的页面，请检查链接。</p>
        <a href="/" onClick={event => navigate(event, '/')}>返回工作台</a></section>
    }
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
                className: 'groupStart' in item ? 'nav-group-start' : undefined,
                label: <a className="nav-link" href={item.path} aria-current={page === item ? 'page' : undefined}
                  onClick={event => navigate(event, item.path)}><Icon name={item.icon} size={18} />{item.label}</a>,
              }))} />
          </nav>
          <div className="account-controls">
            <Avatar className="avatar">{session.user.username[0].toUpperCase()}</Avatar>
            <div><strong>{session.user.username}</strong><span>{roleNames[session.user.role]}</span></div>
            <Button ghost loading={logoutPending} onClick={async () => { if (await leave()) onLogout() }} title="退出登录"
              aria-label={logoutPending ? '正在退出…' : '退出登录'}><Icon name="logout" />退出</Button>
          </div>
        </div>
      </div></header>
      <main id="main" tabIndex={-1}>
        <div key={page?.path} className="content">
          {logoutError && <Alert type="error" showIcon title={logoutError} />}
          {back && <a className="back-link" href={back.href} onClick={event => navigate(event, back.href)}>
            <Icon name="arrow" size={16} />返回{back.label}
          </a>}
          {(path !== '/' || !route.valid) && <div className="page-heading">
            <h1 id="page-heading" tabIndex={-1}>{title}</h1>
            {route.valid && shortcut && <CreateButton icon={<Icon name={path === '/datasets' ? 'upload' : 'task'} />} onClick={() => {
              const heading = document.getElementById(shortcut[0])
              heading?.focus({ preventScroll: true })
              heading?.scrollIntoView({ block: 'start' })
            }}>{shortcut[1]}</CreateButton>}
            {route.valid && path === '/rules' && can('rules.validate') && <CreateButton href="/rules/new" onClick={event => navigate(event, '/rules/new')}>
              {can('rules.draft') ? '新建草稿' : '校验并试跑'}
            </CreateButton>}
          </div>}
          {page?.path === '/settings' && <nav className="view-links settings-nav" aria-label="设置分类">
            {settingsLinks.filter(item => item.path !== '/settings/logs' || canPurge).map(item => <a key={item.path} href={item.path} aria-label={item.label}
              aria-current={route.tab?.path === item.path ? 'page' : undefined}
              onClick={event => navigate(event, item.path)}><Icon name={item.icon} size={17} /><span className="wide-label">{item.label}</span><span className="short-label">{item.short}</span></a>)}
          </nav>}
          <Suspense fallback={<p role="status">正在加载页面…</p>}>{renderPage()}</Suspense>
        </div>
      </main>
    </div>
  )
}
