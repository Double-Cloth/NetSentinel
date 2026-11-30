export const modules = [
  { path: '/', label: '工作台', current: '', next: '' },
  { path: '/datasets', label: '数据集', current: '四格式日志补录、事件、诊断与原文查询可用。', next: '接入定时采集、来源状态与断点。' },
  { path: '/rules', label: '规则库', current: 'Count 编译校验与 R-001 固定样例可运行。', next: '接入规则草稿、发布、版本历史与沙箱。' },
  { path: '/tasks', label: '分析任务', current: '独立引擎迭代器、接收器与运行指标已建立。', next: '接入后台队列、任务快照与原子结果发布。' },
  { path: '/alerts', label: '告警', current: 'Count 命中解释、完整证据与稳定指纹已建立。', next: '接入告警持久化、认领、处置与历史。' },
  { path: '/audit', label: '审计', current: '真实审计分页和筛选已接入。', next: '随新增业务操作扩展审计。' },
  { path: '/settings', label: '系统设置', current: '三角色登录、用户管理和会话撤销可用。', next: '日志源配置与飞书通知待接入。' },
] as const

export const progress = [
  ['独立引擎', 'Count、Distinct、Sequence 与证据快照', '产品流程接入'],
  ['日志解析', 'SSH、Nginx Web 补录、事件与原文查询', '定时采集与来源状态'],
  ['规则管理', 'R-001 固定样例', '草稿、发布、版本'],
  ['身份与权限', '三角色登录、用户管理、真实审计', '随新增业务核对权限'],
  ['分析与告警', '引擎入口可运行', '异步任务、告警处置'],
]
