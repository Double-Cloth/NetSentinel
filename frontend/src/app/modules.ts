import { settingsPath } from '../features/notifications/delivery'

export const modules = [
  { path: '/', label: '工作台', icon: 'home' },
  { path: '/datasets', label: '数据集', icon: 'database' },
  { path: '/rules', label: '规则库', icon: 'layers' },
  { path: '/tasks', label: '分析任务', icon: 'task' },
  { path: '/alerts', label: '告警', icon: 'bell' },
  { path: '/audit', label: '审计', icon: 'audit' },
  { path: '/settings', label: '系统设置', icon: 'settings' },
] as const

export const settingsLinks = [
  { path: '/settings', label: '账号与权限', icon: 'users', short: '账号权限' },
  { path: '/settings/sources', label: '日志源与采集设置', icon: 'database', short: '日志源' },
  { path: settingsPath, label: '飞书通知与投递记录', icon: 'bell', short: '飞书通知' },
] as const

// 只允许回到所属列表或原文的告警入口，拒绝外部及跨模块返回地址。
export function detailReturn(parent: string, from: unknown, search: string) {
  if (parent === '/alerts') {
    const back = new URLSearchParams(search).get('back') ?? ''
    if (/^\/(?:alerts|settings\/notifications)?(?:\?[^#]*)?$/.test(back)) {
      const label = back.startsWith(settingsPath) ? '投递记录' : back.startsWith('/alerts') ? '告警列表' : '工作台'
      return { href: back, label }
    }
  }
  if (parent === '/datasets' && typeof from === 'string' && /^\/alerts\/[\w-]+(?:\?[^#]*)?$/.test(from)) {
    return { href: from, label: '告警详情' }
  }
  const labels: Record<string, string> = {
    '/alerts': '告警列表', '/datasets': '数据集列表', '/rules': '规则库', '/tasks': '任务列表', '/settings/sources': '日志源列表',
  }
  return { href: typeof from === 'string' && from.startsWith(parent + '?') ? from : parent, label: labels[parent] }
}
