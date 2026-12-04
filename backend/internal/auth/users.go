package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

var (
	ErrPermission = errors.New("当前角色无权执行此操作")
	ErrInput      = errors.New("用户参数无效，请检查用户名、角色、版本和密码要求")
	ErrConflict   = errors.New("用户已更新或用户名已存在，请重新加载后重试")
	ErrNotFound   = errors.New("用户不存在")
	ErrLastAdmin  = errors.New("至少需要保留一个启用的管理员")
)

type ManagedUser struct {
	User
	Enabled             bool  `json:"enabled"`
	RegistrationPending bool  `json:"registration_pending"`
	RowVersion          int64 `json:"row_version"`
	CreatedAt           int64 `json:"created_at_us"`
}

type Page[T any] struct {
	Items   []T  `json:"items"`
	Limit   int  `json:"limit"`
	Offset  int  `json:"offset"`
	HasMore bool `json:"has_more"`
}

type CreateUser struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     Role   `json:"role"`
}

type UpdateUser struct {
	Role       *Role   `json:"role,omitempty"`
	Enabled    *bool   `json:"enabled,omitempty"`
	Password   *string `json:"password,omitempty"`
	RowVersion int64   `json:"row_version"`
}

func validPassword(password string) bool {
	return utf8.ValidString(password) && utf8.RuneCountInString(password) >= 12 && len(password) <= 72
}

// authorize 在业务事务内复核当前身份，避免鉴权后账号被停用或降权的竞态。
func authorize(ctx context.Context, tx *sql.Tx, actorID string, adminOnly bool) error {
	var role Role
	err := tx.QueryRowContext(ctx, "SELECT role FROM users WHERE id = ? AND enabled = 1", actorID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPermission
	}
	if err != nil {
		return err
	}
	if !role.Valid() || (adminOnly && role != Admin) {
		return ErrPermission
	}
	return nil
}

func (s *Service) Users(ctx context.Context, actorID string, limit, offset int) (Page[ManagedUser], error) {
	page := Page[ManagedUser]{Items: []ManagedUser{}, Limit: limit, Offset: offset}
	if !validPage(limit, offset) {
		return page, ErrInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return page, err
	}
	defer tx.Rollback()
	if err := authorize(ctx, tx, actorID, true); err != nil {
		return page, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, username, role, enabled, registration_pending, row_version, created_at FROM users ORDER BY registration_pending DESC, created_at, id LIMIT ? OFFSET ?`, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		var user ManagedUser
		if err := rows.Scan(&user.ID, &user.Username, &user.Role, &user.Enabled, &user.RegistrationPending, &user.RowVersion, &user.CreatedAt); err != nil {
			return page, err
		}
		if len(page.Items) == limit {
			page.HasMore = true
			break
		}
		page.Items = append(page.Items, user)
	}
	return page, rows.Err()
}

func (s *Service) CreateUser(ctx context.Context, actorID, requestID string, input CreateUser) (ManagedUser, error) {
	if !usernameSyntax.MatchString(input.Username) || !input.Role.Valid() || !validPassword(input.Password) {
		return ManagedUser{}, ErrInput
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return ManagedUser{}, ErrRateLimited
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(input.Password), passwordCost)
	if err != nil {
		return ManagedUser{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ManagedUser{}, err
	}
	defer tx.Rollback()
	if err := authorize(ctx, tx, actorID, true); err != nil {
		return ManagedUser{}, err
	}
	user := ManagedUser{User: User{ID: rand.Text(), Username: input.Username, Role: input.Role}, Enabled: true, RowVersion: 1, CreatedAt: time.Now().UnixMicro()}
	result, err := tx.ExecContext(ctx, `INSERT INTO users(id,username,password_hash,role,created_at) VALUES(?,?,?,?,?) ON CONFLICT(username) DO NOTHING`, user.ID, user.Username, string(hash), user.Role, user.CreatedAt)
	if err != nil {
		return ManagedUser{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return ManagedUser{}, err
	}
	if count != 1 {
		return ManagedUser{}, ErrConflict
	}
	if err := userAudit(ctx, tx, actorID, user.ID, "users.create", requestID, map[string]any{"username": user.Username, "role": user.Role, "enabled": true, "row_version": 1}); err != nil {
		return ManagedUser{}, err
	}
	return user, tx.Commit()
}

func (s *Service) UpdateUser(ctx context.Context, actorID, requestID, id string, input UpdateUser) (ManagedUser, error) {
	if input.RowVersion <= 0 || (input.Role == nil && input.Enabled == nil && input.Password == nil) ||
		(input.Role != nil && !input.Role.Valid()) || (input.Password != nil && !validPassword(*input.Password)) {
		return ManagedUser{}, ErrInput
	}
	var hash []byte
	if input.Password != nil {
		select {
		case s.slots <- struct{}{}:
			defer func() { <-s.slots }()
		default:
			return ManagedUser{}, ErrRateLimited
		}
		var err error
		hash, err = bcrypt.GenerateFromPassword([]byte(*input.Password), passwordCost)
		if err != nil {
			return ManagedUser{}, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ManagedUser{}, err
	}
	defer tx.Rollback()
	if err := authorize(ctx, tx, actorID, true); err != nil {
		return ManagedUser{}, err
	}
	var user ManagedUser
	err = tx.QueryRowContext(ctx, `SELECT id,username,role,enabled,registration_pending,row_version,created_at FROM users WHERE id = ?`, id).Scan(&user.ID, &user.Username, &user.Role, &user.Enabled, &user.RegistrationPending, &user.RowVersion, &user.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ManagedUser{}, ErrNotFound
	}
	if err != nil {
		return ManagedUser{}, err
	}
	if user.RowVersion != input.RowVersion {
		return ManagedUser{}, ErrConflict
	}
	before := map[string]any{"role": user.Role, "enabled": user.Enabled, "row_version": user.RowVersion}
	role, enabled := user.Role, user.Enabled
	if input.Role != nil {
		role = *input.Role
	}
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	if user.RegistrationPending && role != user.Role {
		return ManagedUser{}, ErrInput
	}
	if user.Role == Admin && user.Enabled && (role != Admin || !enabled) {
		var admins int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM users WHERE role = 'admin' AND enabled = 1").Scan(&admins); err != nil {
			return ManagedUser{}, err
		}
		if admins <= 1 {
			return ManagedUser{}, ErrLastAdmin
		}
	}
	result, err := tx.ExecContext(ctx, `UPDATE users SET role=?, enabled=?, registration_pending=CASE WHEN ? THEN 0 ELSE registration_pending END, password_hash=COALESCE(?,password_hash), row_version=row_version+1 WHERE id=? AND row_version=?`, role, enabled, enabled, nullableHash(hash), id, input.RowVersion)
	if err != nil {
		return ManagedUser{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return ManagedUser{}, err
	}
	if count != 1 {
		return ManagedUser{}, ErrConflict
	}
	if role != user.Role || enabled != user.Enabled || input.Password != nil {
		if _, err := tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=?", id); err != nil {
			return ManagedUser{}, err
		}
	}
	user.Role, user.Enabled, user.RowVersion = role, enabled, user.RowVersion+1
	if enabled {
		user.RegistrationPending = false
	}
	if err := userAudit(ctx, tx, actorID, id, "users.update", requestID, map[string]any{"before": before, "after": map[string]any{"role": role, "enabled": enabled, "registration_pending": user.RegistrationPending, "row_version": user.RowVersion}, "password_reset": input.Password != nil}); err != nil {
		return ManagedUser{}, err
	}
	return user, tx.Commit()
}

func nullableHash(hash []byte) any {
	if hash == nil {
		return nil
	}
	return string(hash)
}

func userAudit(ctx context.Context, tx *sql.Tx, actorID, id, action, requestID string, change any) error {
	raw, err := json.Marshal(change)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at) VALUES(?,?,?,'user',?,?,?,'success',?)`, rand.Text(), actorID, action, id, requestID, string(raw), time.Now().UnixMicro())
	return err
}

func validPage(limit, offset int) bool {
	return limit >= 1 && limit <= 100 && offset >= 0 && offset <= 1000000
}
