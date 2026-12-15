package analysis

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
)

var (
	ErrAlertInput      = errors.New("处置参数无效：请提供有效动作、版本、幂等键及 1 至 2000 字符的理由")
	ErrAlertPermission = errors.New("当前用户无权执行此告警操作")
	ErrAlertVersion    = errors.New("告警已被其他人更新，请刷新状态并核对后重试")
	ErrAlertState      = errors.New("当前告警状态不允许此操作；终态只能追加备注")
	ErrAlertKey        = errors.New("幂等键已用于不同的告警操作，请核对原请求")
	ErrAssignee        = errors.New("请选择启用的管理员或分析员，且须与当前负责人不同")
)

type AlertAction struct {
	ID                   string `json:"id"`
	AlertID              string `json:"alert_id"`
	ActorID              string `json:"actor_id"`
	ActorUsername        string `json:"actor_username"`
	Action               string `json:"action"`
	FromStatus           string `json:"from_status"`
	ToStatus             string `json:"to_status"`
	FromAssigneeID       string `json:"from_assignee_id"`
	ToAssigneeID         string `json:"to_assignee_id"`
	FromAssigneeUsername string `json:"from_assignee_username"`
	ToAssigneeUsername   string `json:"to_assignee_username"`
	FromVersion          int64  `json:"from_row_version"`
	RowVersion           int64  `json:"row_version"`
	Reason               string `json:"reason"`
	CreatedAt            int64  `json:"created_at_us"`
}

const actionColumns = `a.id,a.alert_id,a.actor_id,u.username,a.action,a.from_status,a.to_status,
COALESCE(a.from_assignee_id,''),COALESCE(a.to_assignee_id,''),COALESCE(f.username,''),COALESCE(t.username,''),a.from_row_version,a.row_version,a.reason,a.created_at`
const actionJoins = ` FROM alert_actions a JOIN users u ON u.id=a.actor_id LEFT JOIN users f ON f.id=a.from_assignee_id LEFT JOIN users t ON t.id=a.to_assignee_id `

func scanAction(row scanner) (AlertAction, error) {
	var a AlertAction
	err := row.Scan(&a.ID, &a.AlertID, &a.ActorID, &a.ActorUsername, &a.Action, &a.FromStatus, &a.ToStatus, &a.FromAssigneeID, &a.ToAssigneeID, &a.FromAssigneeUsername, &a.ToAssigneeUsername, &a.FromVersion, &a.RowVersion, &a.Reason, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return a, err
}

type Disposition struct {
	Action     string `json:"action"`
	RowVersion int64  `json:"row_version"`
	AssigneeID string `json:"assignee_id,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

func (s *Service) ActOnAlert(ctx context.Context, actor, requestID, key, alertID string, input Disposition) (AlertAction, error) {
	input.Reason = strings.TrimSpace(input.Reason)
	if !keySyntax.MatchString(key) || input.RowVersion < 1 || len(alertID) > 128 || alertID == "" || !slices.Contains([]string{"claim", "assign", "comment", "close", "false_positive"}, input.Action) ||
		!utf8.ValidString(input.Reason) || utf8.RuneCountInString(input.Reason) > 2000 || strings.ContainsRune(input.Reason, 0) || (input.Action != "claim" && input.Reason == "") ||
		(input.Action == "claim" && input.Reason != "") || (input.Action == "assign" && (input.AssigneeID == "" || len(input.AssigneeID) > 128)) || (input.Action != "assign" && input.AssigneeID != "") {
		return AlertAction{}, ErrAlertInput
	}
	operation := "actions"
	if input.Action == "claim" || input.Action == "assign" {
		operation = input.Action
	}
	raw, err := json.Marshal(struct {
		AlertID string
		Input   Disposition
	}{alertID, input})
	if err != nil {
		return AlertAction{}, err
	}
	requestHash := hash(raw)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AlertAction{}, err
	}
	defer tx.Rollback()
	var role string
	err = tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id=? AND enabled=1`, actor).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (role != "admin" && role != "analyst" || (input.Action == "assign" && role != "admin"))) {
		return AlertAction{}, ErrAlertPermission
	}
	if err != nil {
		return AlertAction{}, err
	}
	var previousHash, id string
	err = tx.QueryRowContext(ctx, `SELECT request_hash,id FROM alert_actions WHERE actor_id=? AND operation=? AND idempotency_key=?`, actor, operation, key).Scan(&previousHash, &id)
	if err == nil {
		if previousHash != requestHash {
			return AlertAction{}, ErrAlertKey
		}
		return scanAction(tx.QueryRowContext(ctx, `SELECT `+actionColumns+actionJoins+`WHERE a.id=?`, id))
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return AlertAction{}, err
	}
	var status, assignee string
	var version int64
	err = tx.QueryRowContext(ctx, `SELECT status,COALESCE(assignee_id,''),row_version FROM alerts WHERE id=?`, alertID).Scan(&status, &assignee, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return AlertAction{}, ErrNotFound
	}
	if err != nil {
		return AlertAction{}, err
	}
	if input.Action != "claim" && role != "admin" && actor != assignee {
		return AlertAction{}, ErrAlertPermission
	}
	if version != input.RowVersion {
		return AlertAction{}, ErrAlertVersion
	}
	nextStatus, nextAssignee := status, assignee
	switch input.Action {
	case "claim":
		if status != "open" || assignee != "" {
			return AlertAction{}, ErrAlertState
		}
		nextStatus, nextAssignee = "acknowledged", actor
	case "assign":
		if status != "acknowledged" || assignee == "" {
			return AlertAction{}, ErrAlertState
		}
		var valid bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND enabled=1 AND role IN ('admin','analyst'))`, input.AssigneeID).Scan(&valid); err != nil {
			return AlertAction{}, err
		}
		if !valid || input.AssigneeID == assignee {
			return AlertAction{}, ErrAssignee
		}
		nextAssignee = input.AssigneeID
	case "close", "false_positive":
		if status != "acknowledged" || assignee == "" {
			return AlertAction{}, ErrAlertState
		}
		nextStatus = "closed"
		if input.Action == "false_positive" {
			nextStatus = "false_positive"
		}
	case "comment":
		// admin 可对待处置告警补充背景；终态保留原负责人追加备注的权限。
	}
	var owner any
	if nextAssignee != "" {
		owner = nextAssignee
	}
	updated, err := tx.ExecContext(ctx, `UPDATE alerts SET status=?,assignee_id=?,row_version=row_version+1 WHERE id=? AND row_version=?`, nextStatus, owner, alertID, version)
	if err != nil {
		return AlertAction{}, err
	}
	n, err := updated.RowsAffected()
	if err != nil {
		return AlertAction{}, err
	}
	if n != 1 {
		return AlertAction{}, ErrAlertVersion
	}
	id = rand.Text()
	var previousOwner any
	if assignee != "" {
		previousOwner = assignee
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO alert_actions(id,alert_id,actor_id,operation,idempotency_key,request_hash,request_id,action,from_status,to_status,from_assignee_id,to_assignee_id,from_row_version,row_version,reason,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, alertID, actor, operation, key, requestHash, requestID, input.Action, status, nextStatus, previousOwner, owner, version, version+1, input.Reason, time.Now().UnixMicro()); err != nil {
		return AlertAction{}, err
	}
	change := map[string]any{"action_id": id, "from_status": status, "to_status": nextStatus, "from_assignee_id": assignee, "to_assignee_id": nextAssignee, "from_row_version": version, "row_version": version + 1}
	if err := audit(ctx, tx, actor, "alert."+input.Action, "alert", alertID, requestID, change, "success"); err != nil {
		return AlertAction{}, err
	}
	result, err := scanAction(tx.QueryRowContext(ctx, `SELECT `+actionColumns+actionJoins+`WHERE a.id=?`, id))
	if err != nil {
		return AlertAction{}, err
	}
	return result, tx.Commit()
}

func (s *Service) AlertActions(ctx context.Context, id string, limit, offset int) (pagination.Page[AlertAction], error) {
	page := pagination.New[AlertAction](limit, offset)
	if !pagination.Valid(limit, offset) {
		return page, ErrAlertInput
	}
	var exists bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM alerts WHERE id=?)", id).Scan(&exists); err != nil {
		return page, err
	}
	if !exists {
		return page, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+actionColumns+actionJoins+`WHERE a.alert_id=? ORDER BY a.row_version DESC LIMIT ? OFFSET ?`, id, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanAction(rows)
		if err != nil {
			return page, err
		}
		if len(page.Items) == limit {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, a)
	}
	return page, rows.Err()
}

type Assignee struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

func (s *Service) AlertAssignees(ctx context.Context, actor string, limit, offset int) (pagination.Page[Assignee], error) {
	page := pagination.New[Assignee](limit, offset)
	if !pagination.Valid(limit, offset) {
		return page, ErrAlertInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if err := requireRuleAdmin(ctx, tx, actor); err != nil {
		if errors.Is(err, ErrPermission) {
			err = ErrAlertPermission
		}
		return page, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,username,role FROM users WHERE enabled=1 AND role IN ('admin','analyst') ORDER BY username,id LIMIT ? OFFSET ?`, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var u Assignee
		if err := rows.Scan(&u.ID, &u.Username, &u.Role); err != nil {
			return page, err
		}
		if len(page.Items) == limit {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, u)
	}
	return page, rows.Err()
}
