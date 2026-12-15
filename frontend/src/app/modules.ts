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
  { path: '/settings', label: '账号与权限' },
  { path: '/settings/sources', label: '日志源与采集设置' },
  { path: settingsPath, label: '飞书通知与投递记录' },
]
