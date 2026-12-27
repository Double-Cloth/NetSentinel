export const actions: Record<string, string> = {
  'conversation.append': '保存助手问答', 'conversation.delete': '删除助手对话',
  'auth.login': '登录', 'auth.logout': '退出登录', 'auth.bootstrap': '初始化管理员', 'users.register': '申请账号',
  'users.create': '创建账号', 'users.update': '更新账号', 'rules.install': '安装内置规则', 'rule.host.update': '设置主机规则',
  'rule.publish': '发布规则', 'rule.enabled': '更改默认规则', 'rule.delete': '删除规则', 'rule.draft.save': '保存规则草稿',
  'rule.draft.delete': '删除规则草稿', 'analysis.create': '创建分析任务', 'analysis.succeeded': '完成分析', 'analysis.failed': '分析失败',
  'task.delete': '删除任务', 'task.rename': '修改任务名称', 'dataset.import': '导入日志', 'dataset.reuse': '沿用已有数据集',
  'dataset.delete': '删除数据集', 'dataset.rename': '修改数据集名称', 'dataset.purge': '清除日志数据',
  'source.create': '添加主机', 'source.update': '更新主机', 'source.delete': '删除主机', 'source.test': '测试连接',
  'source.test.finished': '结束连接测试', 'source.scheduled.finished': '结束定时采集', 'source.retry.finished': '结束重试采集', 'source.retry': '重试采集',
  'notification.config': '设置飞书通知', 'notification.test': '测试通知', 'notification.retry': '重试投递',
  'sandbox.create': '创建试跑', 'sandbox.succeeded': '完成试跑', 'sandbox.failed': '试跑失败',
  'alert.claim': '认领告警', 'alert.assign': '转派告警', 'alert.comment': '添加备注', 'alert.close': '关闭告警', 'alert.false_positive': '标记误报',
}
export const objects: Record<string, string> = {
  conversation: '助手对话',
  host: '主机', user: '账号', rule: '规则', source: '日志源', log_source: '日志源', task: '分析任务', dataset: '数据集',
  alert: '告警', sandbox: '试跑', notification_delivery: '投递记录', notification_config: '通知设置',
}

export interface AuditEntry { id: string; actor_id: string; actor_username: string; action: string; object_type: string; object_id: string; request_id: string; change: unknown; result: string; created_at_us: number }

export function AuditResult({ result }: Pick<AuditEntry, 'result'>) {
  return <span className="state" data-tone={result === 'success' ? 'success' : 'danger'}>{result === 'success' ? '成功' : result === 'denied' ? '拒绝' : '失败'}</span>
}
