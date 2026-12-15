package auth

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
)

type AuditEntry struct {
	ID            string          `json:"id"`
	ActorID       string          `json:"actor_id"`
	ActorUsername string          `json:"actor_username"`
	Action        string          `json:"action"`
	ObjectType    string          `json:"object_type"`
	ObjectID      string          `json:"object_id"`
	RequestID     string          `json:"request_id"`
	Change        json.RawMessage `json:"change"`
	Result        string          `json:"result"`
	CreatedAt     int64           `json:"created_at_us"`
}

type AuditFilter struct {
	Limit, Offset                         int
	ActorID, Action, ObjectType, ObjectID string
	FromUS, ToUS                          *int64
}

func (s *Service) AuditLogs(ctx context.Context, actorID string, f AuditFilter) (pagination.Page[AuditEntry], error) {
	page := pagination.New[AuditEntry](f.Limit, f.Offset)
	if !pagination.Valid(f.Limit, f.Offset) || len(f.ActorID) > 128 || len(f.Action) > 128 || len(f.ObjectType) > 128 || len(f.ObjectID) > 128 || (f.FromUS != nil && f.ToUS != nil && *f.FromUS > *f.ToUS) {
		return page, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if err := authorize(ctx, tx, actorID, false); err != nil {
		return page, err
	}
	where, args := []string{"1=1"}, []any{}
	for _, item := range []struct{ column, value string }{{"a.actor_id", f.ActorID}, {"a.action", f.Action}, {"a.object_type", f.ObjectType}, {"a.object_id", f.ObjectID}} {
		if item.value != "" {
			where = append(where, item.column+"=?")
			args = append(args, item.value)
		}
	}
	if f.FromUS != nil {
		where = append(where, "a.created_at>=?")
		args = append(args, *f.FromUS)
	}
	if f.ToUS != nil {
		where = append(where, "a.created_at<=?")
		args = append(args, *f.ToUS)
	}
	args = append(args, f.Limit+1, f.Offset)
	rows, err := tx.QueryContext(ctx, `SELECT a.id,COALESCE(a.actor_id,''),COALESCE(u.username,''),a.action,a.object_type,a.object_id,a.request_id,a.change_json,a.result,a.created_at FROM audit_logs a LEFT JOIN users u ON u.id=a.actor_id WHERE `+strings.Join(where, " AND ")+` ORDER BY a.created_at DESC,a.id LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var entry AuditEntry
		var raw string
		if err := rows.Scan(&entry.ID, &entry.ActorID, &entry.ActorUsername, &entry.Action, &entry.ObjectType, &entry.ObjectID, &entry.RequestID, &raw, &entry.Result, &entry.CreatedAt); err != nil {
			return page, err
		}
		if len(page.Items) == f.Limit {
			page.HasMore = true
			break
		}
		entry.Change = json.RawMessage(raw)
		page.Items = append(page.Items, entry)
	}
	return page, rows.Err()
}
