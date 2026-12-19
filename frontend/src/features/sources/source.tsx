import type { Connection } from './ConnectionFields'
import { formatTime } from '../../shared/api/business'

export interface SourceInput {
  name: string
  format: string
  year?: number
  timezone?: string
  interval_seconds: number
  enabled: boolean
}

export interface Source extends SourceInput {
  connection?: Connection
  id: string
  row_version: number
  health: 'pending' | 'uncollected' | 'healthy' | 'backlogged' | 'failed' | 'disabled' | 'deleted'
  last_success_at_us: number | null
  last_success_age_us: number | null
  next_collection_at_us: number | null
  last_error: { code: string; phase: string; message: string } | null
  next_offset: number
  next_line: number
  generation?: string
}

export const sourceHealth = { pending: '待授权', uncollected: '尚未采集', healthy: '运行正常', backlogged: '采集积压', failed: '采集失败', disabled: '已停用' }
const healthLabels = { ...sourceHealth, deleted: '已删除' }

export const sourcePath = '/sources'
export function utcTime(value: number | null) { return value === null ? '—' : formatTime(value) }
export const refreshSources = () => true
export function SourceHealth({ health }: Pick<Source, 'health'>) {
  const tone = health === 'failed' ? 'danger' : health === 'backlogged' ? 'warning' : health === 'healthy' ? 'success' : undefined
  return <span className="state" data-tone={tone}>{healthLabels[health]}</span>
}
