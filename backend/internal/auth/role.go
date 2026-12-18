// Package auth 负责身份、登录校验及会话生命周期。
package auth

type Role string

const (
	Admin   Role = "admin"
	Analyst Role = "analyst"
	Auditor Role = "auditor"
)

func (r Role) Valid() bool { return r == Admin || r == Analyst || r == Auditor }

// 接口授权和前端操作共用这份清单。对象归属、状态和版本仍由业务事务复核。
func (r Role) permissions() []string {
	if !r.Valid() {
		return nil
	}
	p := []string{
		"auth.me", "auth.logout", "metrics.read", "audit.read", "notifications.read",
		"datasets.read", "sources.read", "rules.read", "tasks.read", "alerts.read",
	}
	if r == Admin || r == Analyst {
		p = append(p, "tasks.create", "tasks.rerun", "rules.validate", "rules.sandbox", "alerts.claim", "alerts.act")
	}
	if r == Admin {
		p = append(p,
			"datasets.import", "datasets.edit", "datasets.delete", "datasets.purge",
			"sources.manage", "sources.test", "sources.retry", "sources.delete",
			"rules.draft", "rules.draft.delete", "rules.publish", "rules.enable", "rules.hosts", "rules.delete",
			"tasks.manage", "tasks.edit", "tasks.delete", // 保留 tasks.manage 兼容旧客户端。
			"alerts.assign", "users.manage", "notifications.manage", "notifications.retry",
		)
	}
	return p
}
