import { requestAPI } from '../../shared/api/business'

export const settingsPath = '/settings/notifications'
export const deliveryPath = '/notifications/deliveries'
export const statusNames = {
  dead: '投递失败', retry_wait: '等待自动重试', pending: '排队中', sending: '发送中', sent: '已发送',
}

export interface Config {
  revision: number
  enabled: boolean
  configured: boolean
  secret_configured: boolean
  key_available: boolean
  webhook_masked?: string
  severities: string[]
  detection_types: string[]
}

export interface Delivery {
  id: string
  alert_id?: string
  status: keyof typeof statusNames
  config_revision: number
  attempts: number
  cycle_attempts: number
  next_at_us: number | null
  error_code?: string
  updated_at_us: number
  row_version: number
}

export function isActive(item: Delivery) {
  return item.status === 'pending' || item.status === 'sending' || item.status === 'retry_wait'
}

// 同一表单提交结果未知时复用原键。响应成功后才允许开启下一次人工操作。
export function deliveryCommand() {
  let pending: { signature: string; key: string } | undefined
  return async (path: string, payload: { revision: number } | { row_version: number; reason: string }, csrf: string) => {
    const body = JSON.stringify(payload)
    const signature = path + body
    if (pending?.signature !== signature) pending = { signature, key: crypto.randomUUID() }
    const result = await requestAPI<Delivery>(path, {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'Idempotency-Key': pending.key }, body,
    }, csrf)
    pending = undefined
    return result
  }
}
