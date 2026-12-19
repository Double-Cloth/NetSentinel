import { Button } from 'antd'
import { settingsPath } from '../features/notifications/delivery'
import type { Session } from '../shared/api/session'
import type { Navigation } from '../shared/ui/navigation'
import { Icon } from '../shared/ui/Icon'

export function Shortcuts({ session, onNavigate }: Pick<Navigation, 'onNavigate'> & { session: Session }) {
  const links = {
    admin: [
      ['sources.manage', '/sources?health=failed', '采集失败', 'server'],
      ['users.manage', '/settings?status=pending', '待审账号', 'users'],
    ],
    analyst: [
      ['alerts.claim', '/alerts?status=open', '待认领', 'bell'],
      ['alerts.act', '/alerts?status=acknowledged&assignee_id=' + encodeURIComponent(session.user.id), '我负责的', 'task'],
    ],
    auditor: [
      ['audit.read', '/audit', '审计记录', 'audit'],
      ['notifications.read', settingsPath, '投递记录', 'bell'],
    ],
  } as const
  return <nav className="role-shortcuts" aria-label="常用操作">
    {links[session.user.role].map(([permission, href, label, icon]) => session.permissions.includes(permission) &&
      <Button type="text" title={label} aria-label={label} key={href} href={href} icon={<Icon name={icon} size={16} />} onClick={event => onNavigate(event, href)}>{label}</Button>)}
  </nav>
}
