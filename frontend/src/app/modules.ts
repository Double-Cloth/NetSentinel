export const modules = [
  { path: '/', label: '工作台', current: '', next: '' },
  { path: '/datasets', label: '数据集', current: '四格式日志补录、事件、诊断与原文查询可用。', next: '接入定时采集、来源状态与断点。' },
  { path: '/rules', label: '规则库', current: '可查询固定发布版 R-001 v1 及规范摘要。', next: '接入规则草稿、发布、版本历史与沙箱。' },
  { path: '/tasks', label: '分析任务', current: 'SSH 补录自动分析、手动复核、原快照重跑与真实进度可用。', next: '接入定时采集批次及规则选择。' },
  { path: '/alerts', label: '告警', current: '真实告警、完整证据与原文追溯可用，重跑复用告警。', next: '接入认领、处置、历史与通知。' },
  { path: '/audit', label: '审计', current: '真实审计分页和筛选已接入。', next: '随新增业务操作扩展审计。' },
  { path: '/settings', label: '系统设置', current: '三角色登录、用户管理和会话撤销可用。', next: '日志源配置与飞书通知待接入。' },
] as const

export const progress = [
  ['独立引擎', 'Count、Distinct、Sequence 与证据快照', '更多规则的产品流程接入'],
  ['日志解析', 'SSH、Nginx Web 补录、事件与原文查询', '定时采集与来源状态'],
  ['规则管理', '固定发布版 R-001 v1 查询', '草稿、发布、版本治理'],
  ['身份与权限', '三角色登录、用户管理、真实审计', '随新增业务核对权限'],
  ['分析与告警', '补录自动任务、重跑、站内告警与证据', '采集批次接入、告警处置'],
]
