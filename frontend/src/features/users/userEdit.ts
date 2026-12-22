import type { Session } from '../../shared/api/session'

type UserFields = { role: Session['user']['role']; enabled: boolean }

// 并发修改时仅保留本次明确编辑的字段，未编辑字段采用服务器当前值。
export function reconcileUserEdit(previous: UserFields, latest: UserFields, input: UserFields): UserFields {
  return {
    role: input.role === previous.role ? latest.role : input.role,
    enabled: input.enabled === previous.enabled ? latest.enabled : input.enabled,
  }
}
