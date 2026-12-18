import { ResourceTable } from '../../shared/ui/ResourceTable'
import { Empty } from 'antd'
import { JSONDetails } from '../../shared/ui/JSONDetails'
import { FilterForm } from '../../shared/ui/FilterPanel'
import { pageURL, type Navigation } from '../../shared/ui/navigation'
import { useAPI, formatTime, type Page } from '../../shared/api/business'
import { PageControls, QueryState, RefreshButton } from '../../shared/ui/QueryState'

const actions: Record<string, string> = {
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
const objects: Record<string, string> = {
  host: '主机', user: '账号', rule: '规则', source: '日志源', log_source: '日志源', task: '分析任务', dataset: '数据集',
  alert: '告警', sandbox: '试跑', notification_delivery: '投递记录', notification_config: '通知设置',
}

interface AuditEntry { id: string; actor_id: string; actor_username: string; action: string; object_type: string; object_id: string; request_id: string; change: unknown; result: string; created_at_us: number }

export function AuditPanel({ search, go }: { search: string } & Pick<Navigation, 'go'>) {
  const params = new URLSearchParams(search)
  const query = useAPI<Page<AuditEntry>>(`/audit-logs?${params.toString()}`)
  return <>
    <p className="page-description">审计记录按创建日期（UTC）从新到旧排列。可按操作者、动作或对象筛选。</p>
    <section className="panel" aria-labelledby="audit-heading">
      <div className="section-heading"><h2 id="audit-heading">审计记录</h2>
        <RefreshButton loading={query.loading} onClick={query.reload}>刷新审计</RefreshButton>
      </div>
      <FilterForm path="/audit" params={params} go={go} label="筛选审计" time fields={[
        { name: 'actor_id', label: '操作者 ID' }, { name: 'action', label: '动作', placeholder: '例如 users.create' },
        { name: 'object_id', label: '对象 ID' }, { name: 'object_type', label: '对象类型' },
      ]} />
      <QueryState {...query} retry={query.reload} />
      {query.data && <>
        {query.data.items.length === 0 ? <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="没有符合条件的审计记录。" /> : <ResourceTable key={search} label="审计记录表" responsive={false} items={query.data.items} identify={entry => entry.id}
            groupBy={entry => formatTime(entry.created_at_us).slice(0, 10)} groupMode="date"
            columns={[
              { title: '时间（UTC）', key: '时间', width: 154,
                render: (_, entry) => {
                  const time = formatTime(entry.created_at_us)
                  return <time title={time}>{time === '—' ? time : time.slice(11, -4)}</time>
                } },
              { title: '操作者 / 动作', key: '操作者 / 动作',
                render: (_, entry) => <>{entry.actor_username || '系统'}<br />{actions[entry.action] ?? entry.action}<details><summary>操作者 ID</summary><code>{entry.actor_id || '无'}</code></details></> },
              { title: '对象', key: '对象',
                render: (_, entry) => <>{objects[entry.object_type] ?? entry.object_type}<details><summary>查看标识</summary><code>{entry.object_id}</code></details></> },
              { title: '结果与变更', key: '结果与变更',
                render: (_, entry) => <><span className="state" data-tone={entry.result === 'success' ? 'success' : 'danger'}>{entry.result === 'success' ? '成功' : entry.result === 'denied' ? '拒绝' : '失败'}</span><JSONDetails title="变更与请求标识" value={entry.change}><code>{entry.action} · {entry.request_id}</code></JSONDetails></> },
            ]} />}
        <PageControls page={query.data} onPage={value => go(pageURL('/audit', params, value))} />
      </>}
    </section>
  </>
}
