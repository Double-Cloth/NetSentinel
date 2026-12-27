import { lazy, Suspense, useState } from 'react'
import { Alert, Avatar, Button, Drawer, Dropdown, Result, Skeleton } from 'antd'
import { ThemeToggle, useMedia } from './DesignProvider'
import { useLiveUpdates } from '../shared/api/business'
import { useNavigation } from './useNavigation'
import { Brand, Icon } from '../shared/ui/Icon'
import { modules, navigationGroups, settingsLinks, type matchRoute } from './modules'
import type { Navigation } from '../shared/ui/navigation'
import type { Session } from '../shared/api/session'
import { Shortcuts } from './Shortcuts'
import { Overview } from '../features/overview/Overview'
import { WorkspaceAgent } from '../features/agent/WorkspaceAgent'
import { roleNames, roleSummary } from '../shared/api/session'
import { settingsPath } from '../features/notifications/delivery'

const SourceDetail = lazy(() => import('../features/sources/SourcesPanel')
  .then(module => ({ default: module.SourceDetail })).catch(pageFailure))
const SourcesPanel = lazy(() => import('../features/sources/SourcesPanel')
  .then(module => ({ default: module.SourcesPanel })).catch(pageFailure))
const NotificationsPanel = lazy(() => import('../features/notifications/NotificationsPanel')
  .then(module => ({ default: module.NotificationsPanel })).catch(pageFailure))
const AlertsPanel = lazy(() => import('../features/analysis/AlertsPanel')
  .then(module => ({ default: module.AlertsPanel })).catch(pageFailure))
const AlertDetail = lazy(() => import('../features/analysis/AlertsPanel')
  .then(module => ({ default: module.AlertDetail })).catch(pageFailure))
const SandboxDetail = lazy(() => import('../features/analysis/SandboxPanel')
  .then(module => ({ default: module.SandboxDetail })).catch(pageFailure))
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
const TaskDetail = lazy(() => import('../features/analysis/TaskDetail')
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
  onSwitch: () => void
}

export function App({ session, logoutPending, logoutError, onLogout, onSwitch }: AppProps) {
  const { route, back, onNavigate: navigate, go, menuOpen, setMenuOpen, leave } = useNavigation()
  const { page, path, search, title, kind, id, version } = route
  const syncFailed = useLiveUpdates()
  const mobile = useMedia('(max-width: 960px)')
  const [collapsed, setCollapsed] = useState(false)
  const can = (permission: string) => session.permissions.includes(permission)
  const canPurge = session.user.role === 'admin' && can('datasets.purge')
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
      case '/me': return <AlertsPanel {...props} personal />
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
      case '/settings': return <UsersPanel {...props} onSwitch={onSwitch} />
      case '/audit': return can('audit.read') ? <AuditPanel search={search} go={go} />
        : <Alert showIcon type="error" title="当前账号没有查阅审计记录的权限。" />
      default: return <Result status="404" title="页面不存在" subTitle="此地址没有对应的页面，请检查链接。"
        extra={<Button type="primary" href="/" onClick={event => navigate(event, '/')}>返回工作台</Button>} />
    }
  }

  const sidebar = <Sidebar key={route.tab?.path} route={route} onNavigate={navigate} canPurge={canPurge} canAudit={can('audit.read')} />
  return (
    <div className={collapsed ? 'app-shell collapsed' : 'app-shell'}>
      <a className="skip-link" href="#main" onClick={() => setMenuOpen(false)}>跳到主要内容</a>
      <header className="masthead">
        {mobile && <Button type="text" aria-label="打开菜单" aria-expanded={menuOpen}
          icon={<Icon name="menu" />} onClick={() => setMenuOpen(true)} />}
        <a className="home-link" href="/" onClick={event => navigate(event, '/')}><Brand /></a>
        <Shortcuts session={session} onNavigate={navigate} />
        <ThemeToggle />
        <Dropdown trigger={['click']} placement="bottomRight" classNames={{ root: 'account-popup' }} menu={{ items: [
          { key: 'role', type: 'group', label: <div className="account-role">
            <strong>{session.user.username} · {roleNames[session.user.role]}</strong>
            <div>{roleSummary[session.user.role]}</div>
          </div>, children: [
            { key: 'my-alerts', icon: <Icon name="bell" size={16} />, label: '我的告警',
              onClick: async () => { if (await leave()) go('/me', true) } },
            { key: 'account', icon: <Icon name="user" size={16} />, label: '账号与权限',
              onClick: async () => { if (await leave()) go('/settings', true) } },
            { key: 'switch', icon: <Icon name="switch" size={16} />, label: '切换账号',
              onClick: async () => { if (await leave()) onSwitch() } },
            { key: 'logout', icon: <Icon name="logout" size={16} />, label: '退出当前账号',
              onClick: async () => { if (await leave()) onLogout() } },
          ] },
        ] }}>
          <Button className="account" type="text" loading={logoutPending} aria-label={session.user.username + ' 账号菜单'}
            title={roleSummary[session.user.role]}>
            <Avatar size={28}>{session.user.username[0].toUpperCase()}</Avatar>
            <span className="username">{session.user.username}</span><Icon name="down" />
          </Button>
        </Dropdown>
      </header>
      {mobile
        ? <Drawer getContainer={false} title="导航" placement="left" size={264} open={menuOpen} onClose={() => setMenuOpen(false)}
            styles={{ body: { padding: 0 } }}>{sidebar}</Drawer>
        : <aside className="sidebar">
            {sidebar}
            <Button className="collapse-toggle" size="small" shape="circle" aria-label={collapsed ? '展开侧栏' : '收起侧栏'}
              aria-expanded={!collapsed} icon={<Icon name="right" size={14} />} onClick={() => setCollapsed(value => !value)} />
          </aside>}
      <main id="main" tabIndex={-1}>
        <div key={path} className="content">
          {syncFailed && <Alert type="warning" showIcon title="实时同步中断，数据可能已过期。连接恢复后将自动更新。" />}
          {logoutError && <Alert type="error" showIcon title={logoutError} />}
          {back && <a className="back-link" href={back.href} onClick={event => navigate(event, back.href)}>
            <Icon name="arrow" size={16} />返回{back.label}
          </a>}
          {(!['/', '/datasets', '/tasks', '/sources', '/rules'].includes(path) || !route.valid) && <div className="page-heading">
            <h1 id="page-heading" tabIndex={-1}>{title}</h1>
          </div>}
          <Suspense fallback={<div className="panel" role="status" aria-label="正在加载页面"><Skeleton active /></div>}>{renderPage()}</Suspense>
        </div>
      </main>
      <WorkspaceAgent key={session.user.id + ':' + session.user.role} session={session} onNavigate={navigate}
        context={id && route.valid && (kind === 'alert' || kind === 'task' || kind === 'source') ? { kind, id } : undefined} />
    </div>
  )
}

function Sidebar({ route, onNavigate, canPurge, canAudit }: Pick<Navigation, 'onNavigate'> & {
  route: ReturnType<typeof matchRoute>; canPurge: boolean; canAudit: boolean
}) {
  const settings = route.page?.path === '/settings'
  const [expanded, setExpanded] = useState(settings)

  function link(item: typeof modules[number] | typeof settingsLinks[number], active: boolean) {
    return <a key={item.path} className="nav-link" href={item.path} title={item.label} aria-label={item.label}
      aria-current={active ? 'page' : undefined} onClick={event => onNavigate(event, item.path)}>
      <Icon name={item.icon} size={16} /><span>{item.label}</span>
    </a>
  }

  return <nav className="side-menu" aria-label="主要导航">
    {navigationGroups.map(group => <div key={group.label} role="group" aria-label={group.label} className="nav-group">
      <div className="nav-caption" aria-hidden="true">{group.label}</div>
      {group.items.map(item => {
        if (item.path === '/audit' && !canAudit) return null
        if (item.path !== '/settings') return link(item, route.page === item)
        return <div key={item.path}>
          <button className="nav-link" type="button" title={item.label} aria-label={item.label}
            aria-expanded={expanded} aria-controls="settings-links" data-active={settings}
            onClick={() => setExpanded(value => !value)}>
            <Icon name={item.icon} size={16} /><span>{item.label}</span><Icon name="down" />
          </button>
          <div id="settings-links" hidden={!expanded}>
            {settingsLinks.filter(tab => tab.path !== '/settings/logs' || canPurge).map(tab => link(tab, route.tab === tab))}
          </div>
        </div>
      })}
    </div>)}
  </nav>
}
