package auth

import (
	"slices"
	"testing"
)

func TestSessionPermissions(t *testing.T) {
	for _, role := range []Role{Admin, Analyst, Auditor, "unknown"} {
		p := sessionFor(User{Role: role}, "synthetic").Permissions
		for _, tc := range []struct {
			allowed bool
			names   []string
		}{
			{role.Valid(), []string{"audit.read", "tasks.read", "alerts.read", "metrics.read"}},
			{role == Admin || role == Analyst, []string{"tasks.create", "tasks.rerun", "alerts.claim", "alerts.act", "rules.sandbox", "rules.validate"}},
			{role == Admin, []string{"tasks.edit", "tasks.delete", "tasks.manage", "datasets.purge", "alerts.assign", "sources.test", "sources.retry", "sources.delete", "rules.hosts", "rules.delete", "rules.draft.delete", "notifications.retry", "users.manage"}},
		} {
			for _, name := range tc.names {
				if slices.Contains(p, name) != tc.allowed {
					t.Errorf("角色 %s 的权限 %s 应为 %t", role, name, tc.allowed)
				}
			}
		}
	}
}
