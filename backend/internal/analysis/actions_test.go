package analysis

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func actionFixture(t *testing.T) (*Service, *repository.Store, Alert, Task) {
	t.Helper()
	s, datasets, store := setup(t)
	d := importSSH(t, datasets, "ssh_r001_hit.log")
	if _, err := s.processNext(t.Context()); err != nil {
		t.Fatal(err)
	}
	alerts, err := s.Alerts(t.Context(), Filter{Limit: 25})
	if err != nil || len(alerts.Items) != 1 {
		t.Fatal(alerts, err)
	}
	tasks, err := s.Tasks(t.Context(), Filter{DatasetID: d.ID, Limit: 25})
	if err != nil || len(tasks.Items) != 1 {
		t.Fatal(tasks, err)
	}
	return s, store, alerts.Items[0], tasks.Items[0]
}

func TestAlertActionsConcurrentClaimAndIdempotentLifecycle(t *testing.T) {
	s, store, original, task := actionFixture(t)
	ctx := t.Context()
	if _, err := store.DB.Exec(`INSERT INTO users(id,username,password_hash,role,created_at) VALUES('other','other','synthetic','analyst',0)`); err != nil {
		t.Fatal(err)
	}
	beforeAudit := count(t, store, "audit_logs")
	type outcome struct {
		actor  string
		action AlertAction
		err    error
	}
	results := make(chan outcome, 2)
	for _, actor := range []string{"admin", "analyst"} {
		go func() {
			a, e := s.ActOnAlert(ctx, actor, "race", "claim-"+actor, original.ID, Disposition{Action: "claim", RowVersion: 1})
			results <- outcome{actor, a, e}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || !errors.Is(second.err, ErrAlertVersion) {
		t.Fatal("并发认领必须恰好成功一次", first, second)
	}
	claimed, err := s.Alert(ctx, original.ID)
	if err != nil || claimed.Status != "acknowledged" || claimed.AssigneeID != first.actor || claimed.RowVersion != 2 || claimed.AssigneeUsername != first.actor {
		t.Fatal(claimed, err)
	}
	if count(t, store, "alert_actions") != 1 || count(t, store, "audit_logs") != beforeAudit+1 {
		t.Fatal("失败认领产生历史或审计")
	}
	again, err := s.ActOnAlert(ctx, first.actor, "retry", "claim-"+first.actor, original.ID, Disposition{Action: "claim", RowVersion: 1})
	if err != nil || again.ID != first.action.ID || again.RowVersion != 2 {
		t.Fatal("认领幂等重试未复用", again, err)
	}
	if _, err := s.ActOnAlert(ctx, first.actor, "conflict", "claim-"+first.actor, original.ID, Disposition{Action: "claim", RowVersion: 2}); !errors.Is(err, ErrAlertKey) {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "other", "denied", "not-owner", original.ID, Disposition{Action: "comment", RowVersion: 2, Reason: "无权备注"}); !errors.Is(err, ErrAlertPermission) {
		t.Fatal(err)
	}
	assigned, err := s.ActOnAlert(ctx, "admin", "assign", "assign-other", original.ID, Disposition{Action: "assign", RowVersion: 2, AssigneeID: "other", Reason: "由另一位分析员核对"})
	if err != nil || assigned.ToAssigneeID != "other" || assigned.RowVersion != 3 {
		t.Fatal(assigned, err)
	}
	if _, err := s.ActOnAlert(ctx, "analyst", "stale-transfer", "stale-transfer", original.ID, Disposition{Action: "close", RowVersion: 2, Reason: "读取后发生转派"}); !errors.Is(err, ErrAlertPermission) {
		t.Fatal(err)
	}
	pending, err := s.Alerts(ctx, Filter{Limit: 25, Status: "active"})
	if err != nil || len(pending.Items) != 1 {
		t.Fatal("认领后仍应列为待处置", pending, err)
	}
	if _, err := s.ActOnAlert(ctx, "analyst", "former", "former-owner", original.ID, Disposition{Action: "close", RowVersion: 3, Reason: "无权关闭"}); !errors.Is(err, ErrAlertPermission) {
		t.Fatal(err)
	}
	for _, target := range []string{"auditor", "missing", "other"} {
		if _, err := s.ActOnAlert(ctx, "admin", "invalid-target", "invalid-target-"+target, original.ID, Disposition{Action: "assign", RowVersion: 3, AssigneeID: target, Reason: "测试目标"}); !errors.Is(err, ErrAssignee) {
			t.Fatal(target, err)
		}
	}
	if _, err := s.ActOnAlert(ctx, "other", "comment", "comment-key", original.ID, Disposition{Action: "comment", RowVersion: 3, Reason: "<script>literal</script>\n合成排查记录"}); err != nil {
		t.Fatal(err)
	}
	closed, err := s.ActOnAlert(ctx, "other", "false-positive", "false-positive-key", original.ID, Disposition{Action: "false_positive", RowVersion: 4, Reason: "授权合成样本，确认误报"})
	if err != nil || closed.ToStatus != "false_positive" || closed.RowVersion != 5 {
		t.Fatal(closed, err)
	}
	for _, action := range []string{"close", "false_positive", "assign"} {
		input := Disposition{Action: action, RowVersion: 5, Reason: "尝试改变终态"}
		if action == "assign" {
			input.AssigneeID = "analyst"
		}
		if _, err := s.ActOnAlert(ctx, "admin", "terminal", "terminal-"+action, original.ID, input); !errors.Is(err, ErrAlertState) {
			t.Fatal(action, err)
		}
	}
	if _, err := s.ActOnAlert(ctx, "other", "after-terminal", "terminal-comment", original.ID, Disposition{Action: "comment", RowVersion: 5, Reason: "终态后的补充"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "admin", "admin-comment", "admin-comment", original.ID, Disposition{Action: "comment", RowVersion: 6, Reason: "管理员复核"}); err != nil {
		t.Fatal(err)
	}
	// 后续转派、处置不改变原请求的幂等结果。
	replayed, err := s.ActOnAlert(ctx, first.actor, "retry-old", "claim-"+first.actor, original.ID, Disposition{Action: "claim", RowVersion: 1})
	if err != nil || replayed.ID != first.action.ID || replayed.ToAssigneeID != first.actor || replayed.RowVersion != 2 {
		t.Fatal(replayed, err)
	}
	history, err := s.AlertActions(ctx, original.ID, 2, 0)
	if err != nil || len(history.Items) != 2 || !history.HasMore || history.Items[0].RowVersion != 7 || history.Items[1].RowVersion != 6 {
		t.Fatal(history, err)
	}
	last, err := s.AlertActions(ctx, original.ID, 2, 4)
	if err != nil || len(last.Items) != 2 || last.HasMore || last.Items[1].Action != "claim" {
		t.Fatal(last, err)
	}
	owned, err := s.Alerts(ctx, Filter{Limit: 25, AssigneeID: "other", Status: "false_positive"})
	if err != nil || len(owned.Items) != 1 {
		t.Fatal(owned, err)
	}
	rerun, err := s.Create(ctx, "analyst", "rerun-disposed", "rerun-disposed", "", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.processNext(ctx); err != nil {
		t.Fatal(err)
	}
	rerun, err = s.Task(ctx, rerun.ID)
	if err != nil || rerun.ReusedAlerts != 1 || rerun.NewAlerts != 0 {
		t.Fatal(rerun, err)
	}
	after, err := s.Alert(ctx, original.ID)
	if err != nil || after.Status != "false_positive" || after.AssigneeID != "other" || after.RowVersion != 7 || after.Finding.ResultDigest != original.Finding.ResultDigest || count(t, store, "alert_actions") != 6 || count(t, store, "alerts") != 1 {
		t.Fatal("重跑覆盖人工处置", after, err)
	}
	pending, err = s.Alerts(ctx, Filter{Limit: 25, Status: "active"})
	if err != nil || len(pending.Items) != 0 {
		t.Fatal("终态仍出现在待处置中", pending, err)
	}
}

func TestAlertActionsPermissionsValidationAndAtomicFailure(t *testing.T) {
	s, store, alert, _ := actionFixture(t)
	ctx := t.Context()
	for _, actor := range []string{"auditor", "missing"} {
		if _, err := s.ActOnAlert(ctx, actor, "denied", "denied-key", alert.ID, Disposition{Action: "claim", RowVersion: 1}); !errors.Is(err, ErrAlertPermission) {
			t.Fatal(actor, err)
		}
	}
	for _, input := range []Disposition{
		{Action: "claim", RowVersion: 0}, {Action: "claim", RowVersion: 1, Reason: "多余理由"}, {Action: "claim", RowVersion: 1, AssigneeID: "admin"},
		{Action: "unknown", RowVersion: 1}, {Action: "comment", RowVersion: 1, Reason: " \n "}, {Action: "comment", RowVersion: 1, Reason: strings.Repeat("字", 2001)},
		{Action: "comment", RowVersion: 1, Reason: "nul\x00"}, {Action: "assign", RowVersion: 1, Reason: "缺少负责人"},
	} {
		if _, err := s.ActOnAlert(ctx, "admin", "invalid", "invalid-key", alert.ID, input); !errors.Is(err, ErrAlertInput) {
			t.Fatal(input, err)
		}
	}
	if _, err := s.ActOnAlert(ctx, "admin", "no-claim", "no-claim-close", alert.ID, Disposition{Action: "close", RowVersion: 1, Reason: "未认领"}); !errors.Is(err, ErrAlertState) {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "admin", "missing", "missing-key", "missing", Disposition{Action: "claim", RowVersion: 1}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "analyst", "claim", "claim-key", alert.ID, Disposition{Action: "claim", RowVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "analyst", "assign-denied", "assign-denied", alert.ID, Disposition{Action: "assign", RowVersion: 2, AssigneeID: "admin", Reason: "无权转派"}); !errors.Is(err, ErrAlertPermission) {
		t.Fatal(err)
	}
	beforeAudit := count(t, store, "audit_logs")
	if _, err := store.DB.Exec(`CREATE TRIGGER reject_action_audit BEFORE INSERT ON audit_logs WHEN NEW.action='alert.comment' BEGIN SELECT RAISE(ABORT,'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	input := Disposition{Action: "comment", RowVersion: 2, Reason: strings.Repeat("字", 2000)}
	if _, err := s.ActOnAlert(ctx, "analyst", "audit-failed", "atomic-comment", alert.ID, input); err == nil {
		t.Fatal("审计失败仍提交")
	}
	after, err := s.Alert(ctx, alert.ID)
	if err != nil || after.RowVersion != 2 || count(t, store, "alert_actions") != 1 || count(t, store, "audit_logs") != beforeAudit {
		t.Fatal("处置事务未整体回滚", after, err)
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_action_audit; CREATE TRIGGER reject_action_insert BEFORE INSERT ON alert_actions BEGIN SELECT RAISE(ABORT,'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "analyst", "history-failed", "atomic-comment", alert.ID, input); err == nil {
		t.Fatal("历史失败仍提交")
	}
	after, err = s.Alert(ctx, alert.ID)
	if err != nil || after.RowVersion != 2 {
		t.Fatal(after, err)
	}
	if _, err := store.DB.Exec(`DROP TRIGGER reject_action_insert`); err != nil {
		t.Fatal(err)
	}
	comment, err := s.ActOnAlert(ctx, "analyst", "retry-atomic", "atomic-comment", alert.ID, input)
	if err != nil || comment.RowVersion != 3 {
		t.Fatal("失败请求未释放幂等键", comment, err)
	}
	if _, err := store.DB.Exec(`UPDATE alert_actions SET reason='changed'`); err == nil {
		t.Fatal("历史可被覆盖")
	}
	if _, err := store.DB.Exec(`DELETE FROM alert_actions`); err == nil {
		t.Fatal("历史可被删除")
	}
	if _, err := s.ActOnAlert(ctx, "analyst", "close", "close-key", alert.ID, Disposition{Action: "close", RowVersion: 3, Reason: "已核实完成"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE users SET enabled=0 WHERE id='analyst'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ActOnAlert(ctx, "analyst", "disabled", "disabled-key", alert.ID, Disposition{Action: "comment", RowVersion: 4, Reason: "已停用"}); !errors.Is(err, ErrAlertPermission) {
		t.Fatal(err)
	}
	if _, err := s.AlertAssignees(ctx, "analyst", 25, 0); !errors.Is(err, ErrAlertPermission) {
		t.Fatal(err)
	}
	candidates, err := s.AlertAssignees(ctx, "admin", 25, 0)
	if err != nil || len(candidates.Items) != 1 || candidates.Items[0].ID != "admin" {
		t.Fatal(candidates, err)
	}
	if _, err := s.AlertActions(ctx, alert.ID, 0, 0); !errors.Is(err, ErrAlertInput) {
		t.Fatal(err)
	}
	if _, err := s.AlertActions(ctx, "missing", 25, 0); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.ActOnAlert(canceled, "admin", "cancel", "cancel-key", alert.ID, Disposition{Action: "comment", RowVersion: 4, Reason: "取消"}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
