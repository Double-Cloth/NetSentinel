export const modules = [
  { path: '/', label: '工作台', current: '', next: '' },
  { path: '/datasets', label: '数据集', current: '定时采集、四格式补录、事件与原文查询可用。', next: '支持按来源查询批次。' },
  { path: '/rules', label: '规则库', current: '三类规则支持草稿、隔离沙箱、发布、启停和版本比较。', next: '补充规则与使用验收。' },
  { path: '/tasks', label: '分析任务', current: '按来源匹配启用规则，支持自动分析、手动复核和原快照重跑。', next: '支持跨批次上下文。' },
  { path: '/alerts', label: '告警', current: '告警证据、认领、转派、处置历史和重跑状态保留可用。', next: '可核对飞书投递状态。' },
  { path: '/audit', label: '审计', current: '真实审计分页和筛选已接入。', next: '随新增业务操作扩展审计。' },
  { path: '/settings', label: '系统设置', current: '三角色登录、用户管理和会话撤销可用。', next: '支持管理员配置飞书并重投失败通知。' },
] as const
