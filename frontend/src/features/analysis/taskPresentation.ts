import { formatTime } from '../../shared/api/business'
import { phases, type Task } from './types'

export const taskOrigins = { automatic: '自动分析', manual: '手动复核', rerun: '原快照重跑' }
export function taskOrigin(task: Task) { return taskOrigins[task.origin] }

function eventTime(value: number) {
  return formatTime(value).replace(/(?:\.000)? 本地时间$/, '')
}

export function eventRange(task: Pick<Task, 'first_event_us' | 'last_event_us'>) {
  if (task.first_event_us == null || task.last_event_us == null) return '时段未知'
  const start = eventTime(task.first_event_us)
  const end = eventTime(task.last_event_us)
  if (start === end) return start
  return start + ' 至 ' + (start.slice(0, 10) === end.slice(0, 10) ? end.slice(11) : end)
}

export function taskRules({ snapshot }: Task) {
  return snapshot?.rules ?? (snapshot?.rule ? [snapshot.rule] : [])
}

export function taskDescription(task: Task) {
  const phase = phases[task.phase] ?? task.phase
  switch (task.status) {
    case 'succeeded': {
      const count = taskRules(task).length
      const checked = count ? `已检查 ${count} 条规则，` : ''
      if (!task.new_alerts && !task.reused_alerts) return checked + '本次没有关联告警。'
      const results = []
      if (task.new_alerts) results.push(`新增 ${task.new_alerts} 条告警`)
      if (task.reused_alerts) results.push(`复用 ${task.reused_alerts} 条已有告警`)
      return checked + results.join('，') + '。'
    }
    case 'failed': return `${phase}阶段未完成，本次结果未发布。`
    case 'queued': return '任务正在等待执行，开始后会自动更新进度。'
    case 'committing': return '正在保存分析结果，发布完成后可查看关联告警。'
    default: return `${phase}，已读取 ${task.processed_events} / ${task.total_events} 条事件。`
  }
}
