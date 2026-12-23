import type { Config } from './delivery'

export type NotificationSelection = Pick<Config, 'enabled' | 'severities' | 'detection_types'>

function sameSelection(left: string[], right: string[]) {
  const values = new Set(left)
  return values.size === new Set(right).size && right.every(value => values.has(value))
}

// 只合并非敏感字段；未编辑的字段跟进服务器，机器人凭据必须重新核对。
export function reconcileNotificationEdit(previous: NotificationSelection, latest: NotificationSelection, input: NotificationSelection): NotificationSelection {
  return {
    enabled: input.enabled === previous.enabled ? latest.enabled : input.enabled,
    severities: [...(sameSelection(input.severities, previous.severities) ? latest.severities : input.severities)],
    detection_types: [...(sameSelection(input.detection_types, previous.detection_types) ? latest.detection_types : input.detection_types)],
  }
}
