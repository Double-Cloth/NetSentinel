package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

var (
	ErrRegistrationSettingsInput    = errors.New("注册审核设置参数无效")
	ErrRegistrationSettingsConflict = errors.New("注册审核设置已更新，请刷新后重试")
)

type RegistrationSettings struct {
	RequireApproval bool  `json:"require_approval"`
	RowVersion      int64 `json:"row_version"`
}

type RegistrationSettingsUpdate struct {
	RequireApproval *bool `json:"require_approval"`
	RowVersion      int64 `json:"row_version"`
}

func (s *Service) GetRegistrationSettings(ctx context.Context, actorID string) (RegistrationSettings, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RegistrationSettings{}, err
	}
	defer tx.Rollback()
	if err := authorize(ctx, tx, actorID, true); err != nil {
		return RegistrationSettings{}, err
	}
	return readRegistrationSettings(ctx, tx)
}

func readRegistrationSettings(ctx context.Context, tx *sql.Tx) (RegistrationSettings, error) {
	var settings RegistrationSettings
	if err := tx.QueryRowContext(ctx, `SELECT require_approval, row_version FROM registration_settings WHERE id=1`).Scan(&settings.RequireApproval, &settings.RowVersion); err != nil {
		return RegistrationSettings{}, err
	}
	return settings, nil
}

func (s *Service) SetRegistrationSettings(ctx context.Context, actorID, requestID string, input RegistrationSettingsUpdate) (RegistrationSettings, error) {
	if input.RequireApproval == nil || input.RowVersion <= 0 {
		return RegistrationSettings{}, ErrRegistrationSettingsInput
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RegistrationSettings{}, err
	}
	defer tx.Rollback()
	if err := authorize(ctx, tx, actorID, true); err != nil {
		return RegistrationSettings{}, err
	}
	previous, err := readRegistrationSettings(ctx, tx)
	if err != nil {
		return RegistrationSettings{}, err
	}
	if previous.RowVersion != input.RowVersion {
		return RegistrationSettings{}, ErrRegistrationSettingsConflict
	}
	if err := repository.ExecOne(ctx, tx, ErrRegistrationSettingsConflict, `UPDATE registration_settings SET require_approval=?, row_version=row_version+1 WHERE id=1 AND row_version=?`, *input.RequireApproval, input.RowVersion); err != nil {
		return RegistrationSettings{}, err
	}
	settings := RegistrationSettings{RequireApproval: *input.RequireApproval, RowVersion: previous.RowVersion + 1}
	change, err := json.Marshal(map[string]any{"before": previous, "after": settings})
	if err != nil {
		return RegistrationSettings{}, err
	}
	err = repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at) VALUES(?,?,'registration_settings.update','registration_settings','global',?,?,'success',?)`, rand.Text(), actorID, requestID, string(change), time.Now().UnixMicro())
	if err != nil {
		return RegistrationSettings{}, err
	}
	return settings, tx.Commit()
}
