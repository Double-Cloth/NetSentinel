import { errorMessage, jsonRequest, requestAPI, transientFailure } from '../../shared/api/business'
import { ApiError } from '../../shared/api/client'

export type Target = { kind: 'alert' | 'task' | 'source'; id: string }
export type Context = Target
export interface Skill { name: string; title: string; description: string }
export interface Capabilities {
  model_available: boolean
  provider?: string
  unavailable: string
  skills: Skill[]
  tools: { name: string; description: string }[]
}

export const actionLabels = {
  claim: '认领告警', comment: '追加备注', close: '关闭告警', false_positive: '标记误报',
  explain: '调查命中原因', related: '调查关联行为', rerun: '重跑原快照',
  test: '测试连接', retry: '重试采集',
}
export type Proposal = Context & { action: keyof typeof actionLabels; row_version?: number; reason?: string }
export interface AlertBatch {
  action: 'claim' | 'comment' | 'close' | 'false_positive'
  reason?: string
  targets: { id: string; row_version: number }[]
}
export type BatchResult = { id: string; state: 'done' | 'failed' | 'retry' | 'skipped'; text: string }

export interface Reply {
  answer: string
  items: (Target & { label: string })[] | null
  steps: string[]
  proposal?: Proposal
  batch?: AlertBatch
}

export interface Exchange extends Reply {
  question: string
  key: string
  created_at_us: number
  outcome?: { text: string; target?: Target }
  results?: BatchResult[]
}

export interface ConversationInfo {
  id: string
  title: string
  updated_at_us: number
  row_version: number
}

export interface Conversation extends ConversationInfo {
  entries: Omit<Exchange, 'key' | 'proposal' | 'batch' | 'outcome' | 'results'>[]
}

// 从历史中只恢复展示字段。任何操作都需要由当前会话重新生成预览。
export function restore(conversation: Conversation): Exchange[] {
  return conversation.entries.map(({ question, answer, steps, items, created_at_us }, index) => ({
    question, answer, steps, items, created_at_us, key: conversation.id + '-' + index,
  }))
}

export function canConfirm(proposal: Proposal, permissions: string[], info: Capabilities) {
  const { kind, action } = proposal
  const tool = kind === 'source' ? 'prepare_source_' + action : kind === 'task' ? 'prepare_rerun' : 'prepare_alert'
  const permission = kind === 'source' ? 'sources.' + action : kind === 'task' ? 'tasks.rerun'
    : action === 'claim' ? 'alerts.claim' : 'alerts.act'
  return permissions.includes(permission) && info.tools.some(item => item.name === tool)
}

export function canConfirmBatch(reply: Reply, permissions: string[], info: Capabilities) {
  const batch = reply.batch
  if (!batch || reply.proposal || !['claim', 'comment', 'close', 'false_positive'].includes(batch.action)
    || !info.tools.some(tool => tool.name === 'prepare_alert_batch')
    || !['alerts.read', 'alerts.act', 'alerts.claim'].every(p => permissions.includes(p))) return false
  const { targets, reason } = batch
  return Array.isArray(targets) && targets.length > 0 && targets.length <= 20
    && (batch.action === 'claim' ? reason === undefined : !!reason?.trim())
    && new Set(targets.map(t => t.id)).size === targets.length
    && targets.every(t => /^[\w-]{1,128}$/.test(t.id) && Number.isSafeInteger(t.row_version) && t.row_version > 0
      && reply.items?.some(item => item.kind === 'alert' && item.id === t.id))
}

// 按原预览的序号派生独立幂等键，重试即使只剩一条也不改变版本、请求体或键。
export async function commitBatch(batch: AlertBatch, selected: string[], previous: BatchResult[], key: string,
  csrf: string, signal: AbortSignal) {
  const results = new Map(previous.map(result => [result.id, result]))
  let stopped = false
  for (const [index, target] of batch.targets.entries()) {
    signal.throwIfAborted()
    const { id } = target
    if (previous.length ? results.get(id)?.state !== 'retry' : !selected.includes(id)) continue
    if (stopped) {
      results.set(id, { id, state: 'skipped', text: '未提交，请重新查询' })
      continue
    }
    try {
      await commit({ kind: 'alert', id, row_version: target.row_version, action: batch.action, reason: batch.reason },
        key + '-' + index, csrf, signal)
      results.set(id, { id, state: 'done', text: '已完成' })
    } catch (error) {
      signal.throwIfAborted()
      if (error instanceof DOMException && error.name === 'AbortError') throw error
      const status = error instanceof ApiError ? error.status : undefined
      const retry = transientFailure(error) || status === 200
      const ref = error instanceof ApiError && error.requestId ? ' · 请求标识 ' + error.requestId : ''
      results.set(id, { id, state: retry ? 'retry' : 'failed', text: errorMessage(error) + ref })
      stopped = retry || status === 401 || status === 403 || status === undefined
    }
  }
  return Array.from(results.values())
}

export function batchSummary(results: BatchResult[]) {
  const count = (state: BatchResult['state']) => results.filter(row => row.state === state).length
  return '已完成 ' + count('done') + ' 条，失败 ' + count('failed') + ' 条，未提交 ' + count('skipped') + ' 条'
    + (count('retry') ? '，待核对 ' + count('retry') + ' 条。' : '。')
}

export function linkTo(target: Target) {
  return '/' + target.kind + 's/' + encodeURIComponent(target.id)
}

// 只允许已知业务动作。目标路径、版本、幂等键和会话均由工作台负责。
export async function commit(proposal: Proposal, key: string, csrf: string, signal: AbortSignal) {
  const { action, kind, row_version, reason } = proposal
  if (!/^[\w-]+$/.test(proposal.id)) throw new Error('无效的操作对象')
  if (kind === 'source' && (action === 'test' || action === 'retry')) {
    const result = await requestAPI<{ attempt_id: string }>('/log-sources/' + proposal.id + '/' + action,
      { ...jsonRequest('POST', { row_version }, key), signal }, csrf)
    if (typeof result.attempt_id !== 'string' || !/^[\w-]+$/.test(result.attempt_id)) {
      throw new ApiError('未收到有效的操作回执，请先核对详情。', 0)
    }
    return { text: actionLabels[action] + '已排队，请到日志源详情核对结果。', target: proposal }
  }
  const path = linkTo(proposal)
  async function post(suffix: string, body: object) {
    const result = await requestAPI<{ id: string }>(path + suffix, { ...jsonRequest('POST', body, key), signal }, csrf)
    if (typeof result.id !== 'string' || !/^[\w-]+$/.test(result.id)) {
      throw new ApiError('未收到有效的操作回执，请先核对详情。', 0)
    }
    return result
  }
  if (action === 'rerun' && kind === 'task') {
    const result = await post('/rerun', {})
    return { text: '已创建重跑任务。', target: { kind, id: result.id } }
  }
  if (kind === 'alert') {
    if (action === 'explain' || action === 'related') {
      await post('/investigations', { goal: action })
      return { text: '已提交调查，可在告警详情查看进度和报告。', target: proposal }
    }
    if (action === 'claim') await post('/claim', { row_version })
    else if (action === 'comment' || action === 'close' || action === 'false_positive') {
      await post('/actions', { action, row_version, reason })
    } else throw new Error('无效的告警操作')
    return { text: actionLabels[action] + '已完成。', target: proposal }
  }
  throw new Error('无效的操作对象')
}
