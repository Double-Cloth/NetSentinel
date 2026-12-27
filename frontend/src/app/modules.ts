import { settingsPath } from '../features/notifications/delivery'

export const navigationGroups = [
  { label: '监控与处置', items: [
    { path: '/', label: '工作台', icon: 'home' },
    { path: '/alerts', label: '告警', icon: 'bell' },
    { path: '/me', label: '我的', icon: 'user' },
  ] },
  { label: '检测分析', items: [
    { path: '/tasks', label: '分析任务', icon: 'task' },
    { path: '/rules', label: '规则库', icon: 'layers' },
  ] },
  { label: '日志接入', items: [
    { path: '/sources', label: '源主机', icon: 'server' },
    { path: '/datasets', label: '数据集', icon: 'database' },
  ] },
  { label: '系统管理', items: [
    { path: '/audit', label: '审计记录', icon: 'audit' },
    { path: '/settings', label: '系统设置', icon: 'settings' },
  ] },
] as const

export const modules = navigationGroups.map(group => group.items).flat()

export const settingsLinks = [
  { path: '/settings', label: '账号与权限', icon: 'users' },
  { path: settingsPath, label: '飞书通知与投递记录', icon: 'send' },
  { path: '/settings/logs', label: '日志数据管理', icon: 'archive' },
] as const

const details = [
  ['dataset', /^\/datasets\/([\w-]+)$/, '/datasets', '数据集详情'],
  ['task', /^\/tasks\/([\w-]+)$/, '/tasks', '任务详情'],
  ['alert', /^\/alerts\/([\w-]+)$/, '/alerts', '告警详情'],
  ['source', /^\/sources\/([\w-]+)$/, '/sources', '日志源详情'],
  ['new', /^\/rules\/new$/, '/rules', '新建规则'],
  ['edit', /^\/rules\/([\w-]+)\/edit$/, '/rules', '编辑规则'],
  ['version', /^\/rules\/([\w-]+)\/versions\/([1-9]\d*)$/, '/rules', '规则版本'],
  ['sandbox', /^\/rules\/sandbox\/([\w-]+)$/, '/rules', '试跑结果'],
] as const

const alertFilters = 'limit offset source_host status dataset_id severity rule_id src_ip task_id from_us to_us'
const filters: Record<string, string> = {
  '/': 'from_us to_us',
  '/alerts': alertFilters + ' assignee_id view',
  '/me': alertFilters,
  '/tasks': 'limit offset dataset_id source_host status q origin from_us to_us',
  '/rules': 'q source type severity enabled deleted draft_offset draft_q',
  '/datasets': 'limit offset source log_source_id q status origin from_us to_us',
  '/audit': 'limit offset actor_id action object_type object_id from_us to_us',
  '/settings': 'limit offset q role status',
  '/sources': 'limit offset q format health order',
  [settingsPath]: 'limit offset status alert_id',
  dataset: 'limit offset view line source src_ip username classification from_us to_us',
  source: 'limit offset attempt status kind from_us to_us',
  alert: 'limit offset back',
  version: 'offset compare',
}

// 对 URL 中的内部参数也做唯一性与边界检查。非法条件不能被静默删去并扩大查询。
function validSearch(kind: string, search: string) {
  const keys = new Set(filters[kind]?.split(' '))
  const params = new URLSearchParams(search)
  if (/[;#]|%(?![\da-f]{2})/i.test(search)) return false
  for (const [key, value] of params) {
    if (!keys.delete(key) || value.includes('\ufffd')) return false
    if (key.endsWith('offset') && (!/^\d+$/.test(value) || Number(value) > 1000000)) return false
    if (key === 'limit' && (!/^\d+$/.test(value) || Number(value) < 1 || Number(value) > 100)) return false
    if (kind === '/me' && key === 'status' && !['acknowledged', 'closed', 'false_positive'].includes(value)) return false
    if ((key === 'line' || key === 'compare') && !/^[1-9]\d*$/.test(value)) return false
    if (key.endsWith('_us') && !/^-?\d{1,19}$/.test(value)) return false
    if (key === 'attempt' && !/^[\w-]+$/.test(value)) return false
    if (key === 'view' && !(kind === 'dataset' ? ['events', 'lines'] : ['summary']).includes(value)) return false
  }
  return true
}

export function matchRoute(url: string) {
  const separator = url.indexOf('?')
  const path = (separator < 0 ? url : url.slice(0, separator)).replace(/^\/settings\/sources(?=\/|$)/, '/sources')
  const search = separator < 0 ? '' : url.slice(separator + 1)
  const detail = details.find(([, pattern]) => pattern.test(path))
  const match = detail?.[1].exec(path)
  const parent = detail?.[2] ?? (path === '/settings/users' ? '/settings' : path)
  const tab = settingsLinks.find(item => item.path === parent)
  const page = modules.find(item => item.path === (tab ? '/settings' : parent))
  const kind = detail?.[0] ?? parent
  return { path, search, parent, page, tab, kind, id: match?.[1], version: match?.[2],
    title: detail?.[3] ?? tab?.label ?? page?.label ?? '页面不存在',
    detail: !!detail, valid: validSearch(kind, search) }
}

const labels: Record<string, string> = {
  '/alerts': '告警列表', '/me': '我的告警', '/datasets': '数据集列表', '/rules': '规则库', '/tasks': '任务列表',
  '/sources': '日志源列表', [settingsPath]: '投递记录', '/': '工作台',
}

export function detailReturn(parent: string, from: unknown, search: string) {
  // 公开深链接只接受明确的列表，跨业务详情仅接收站内历史项。
  if (parent === '/alerts') {
    const back = new URLSearchParams(search).get('back')
    if (back) {
      const route = matchRoute(back)
      if (route.valid && ['/alerts', '/me', settingsPath, '/'].includes(route.path)) return { href: back, label: labels[route.path] }
    }
  }
  if (typeof from === 'string') {
    const route = matchRoute(from)
    if (route.valid && route.page && (route.path === parent || route.path === '/' || route.detail)) {
      return { href: from, label: labels[route.path] ?? route.title }
    }
  }
  return { href: parent, label: labels[parent] }
}
