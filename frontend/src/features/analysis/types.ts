import type { LogEvent } from '../datasets/types'

export interface PublishedRule {
  rule_id: string
  name: string
  source: string
  type: RuleKind
  enabled: boolean
  row_version: number
  published_by: string | null
  published_by_username: string | null
  published_at_us: number
  draft_revision: number | null
  snapshot: { version: number; spec_hash: string; engine_semantics_version: string; spec: RuleSpec }
}
export type RuleKind = 'count' | 'distinct' | 'sequence'
export const ruleKinds: Record<RuleKind, string> = { count: '按次数统计', distinct: '按不同值统计', sequence: '按事件顺序检测' }
export interface RuleSpec {
  schema_version: number
  rule_id: string
  name: string
  description?: string
  source: string
  type: RuleKind
  severity: string
  group_by: string[]
  window_seconds: number
  where?: unknown
  threshold?: number
  distinct_field?: string
  stages?: { stage_id: string; where: unknown; min_count: number }[]
}
export interface DraftSummary { rule_id: string; draft_revision: number; updated_at_us: number }
export interface Draft extends Omit<DraftSummary, 'updated_at_us'> { spec: RuleSpec; row_version: number }
export interface Task {
  display_name?: string
  row_version?: number
  deleted?: boolean
  source_host: string
  first_event_us: number
  last_event_us: number
  id: string
  dataset_id: string
  origin: 'automatic' | 'manual' | 'rerun'
  status: string
  phase: string
  created_at_us: number
  total_events: number
  processed_events: number
  new_alerts: number
  reused_alerts: number
  error_code?: string
  snapshot_hash: string
  snapshot?: { source_scope?: { source_id: string }; dataset_id: string; dataset_digest: string; parser_version: string; rule?: PublishedRule['snapshot']; rules?: PublishedRule['snapshot'][]; engine_build: string }
  stats: { input_events?: number; findings?: number; evidence_refs?: number; engine_elapsed_ns?: number }
}
export interface Alert {
  source_host: string
  rule_name: string
  id: string
  status: string
  row_version: number
  assignee_id: string
  assignee_username: string
  finding: Finding
}
export type AlertSummary = Omit<Alert, 'finding'> & {
  finding: Pick<Finding, 'rule_id' | 'rule_version' | 'severity' | 'group_values' | 'trigger_time_us'>
}

export interface AlertAction {
  id: string; alert_id: string; actor_id: string; actor_username: string; action: string
  from_status: string; to_status: string; from_assignee_id: string; to_assignee_id: string
  from_assignee_username: string; to_assignee_username: string
  from_row_version: number; row_version: number; reason: string; created_at_us: number
}
export interface Assignee { id: string; username: string; role: 'admin' | 'analyst' }
export interface Evidence { ordinal: number; stage_id: string; event: LogEvent }
export const taskStatus: Record<string, string> = { queued: '排队中', running: '运行中', committing: '正在发布', succeeded: '已完成', failed: '失败' }
export const phases: Record<string, string> = { queued: '等待执行', reading: '读取日志', detecting: '检查规则', writing: '整理结果', committing: '保存结果', completed: '完成', initializing: '初始化' }
export const severityNames: Record<string, string> = { low: '低', medium: '中', high: '高', critical: '严重' }
export const alertStatus: Record<string, string> = { open: '待处置', acknowledged: '已认领', closed: '已关闭', false_positive: '误报' }
export const isActive = (task: Task) => !['succeeded', 'failed'].includes(task.status)
export const canRerun = (task: Task) => !isActive(task) && !!task.snapshot

export interface Finding {
  dataset_id: string; rule_id: string; rule_version: number; spec_hash: string; engine_semantics_version: string
  severity: string; detection_type: RuleKind; actual_count: number; threshold: number; reason_code: string; fingerprint: string; result_digest: string
  window_start_us: number; window_end_us: number; trigger_time_us: number; trigger_event_id: string; first_evidence_time_us: number
  group_fields: string[]; group_values: unknown[]
  distinct_field?: string; actual_distinct?: number; unique_values?: unknown[]; stage_counts?: Record<string, number>
  evidence: { event_id: string; event_index: number; event_time_us: number; stage_id?: string; raw_ref: LogEvent['raw_ref'] }[]
}
export interface SandboxTask {
  id: string; dataset_id: string; status: string; error_code?: string; created_at_us: number; expires_at_us: number
  snapshot: Task['snapshot']; findings: Finding[]
  stats: Task['stats'] & { rules?: Record<string, { evaluated_events: number; matched_events: number; skipped_missing_group: number; skipped_missing_distinct?: number }> }
}
