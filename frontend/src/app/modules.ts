export const modules = [
  { path: '/', label: '工作台', current: '', next: '' },
  { path: '/datasets', label: '数据集', current: '定时采集、四格式补录、事件与原文查询可用。', next: '跨批次上下文与稳定去重。' },
  { path: '/rules', label: '规则库', current: '三类规则均可校验、发布、启停和比较版本。', next: '接入规则沙箱。' },
  { path: '/tasks', label: '分析任务', current: '按来源匹配启用规则，支持自动分析、手动复核和原快照重跑。', next: '接入跨批次分析。' },
  { path: '/alerts', label: '告警', current: '真实告警、完整证据与原文追溯可用，重跑复用告警。', next: '接入认领、处置、历史与通知。' },
  { path: '/audit', label: '审计', current: '真实审计分页和筛选已接入。', next: '随新增业务操作扩展审计。' },
  { path: '/settings', label: '系统设置', current: '三角色登录、用户管理和会话撤销可用。', next: '后续接入飞书通知。' },
] as const

export const progress = [
  ['独立引擎', 'Count、Distinct、Sequence 与证据快照', '更多规则的产品流程接入'],
  ['日志解析', '定时采集、Web 补录、事件与原文查询', '跨批次上下文'],
  ['规则管理', '三类草稿、不可变发布、启停与版本差异', '沙箱试跑'],
  ['身份与权限', '三角色登录、用户管理、真实审计', '随新增业务核对权限'],
  ['分析与告警', '采集与补录自动任务、重跑、站内告警与证据', '告警处置与通知'],
]
