package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var ErrRegistrationUnavailable = errors.New("管理员尚未初始化，暂不能申请账号")

type RegistrationResult struct {
	Status string `json:"status"`
}

type RegistrationSettings struct {
	RequireApproval bool  `json:"require_approval"`
	RowVersion      int64 `json:"row_version"`
}

const registrationTokenLifetime = 15 * time.Minute

type registrationLimits struct {
	mu     sync.Mutex
	start  time.Time
	counts map[string]int
	total  int
}

func (l *registrationLimits) allow(ip string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.start) >= time.Minute {
		l.start, l.counts, l.total = now, make(map[string]int), 0
	}
	if len(l.counts) >= 4096 || l.counts[ip] >= 5 || l.total >= 100 {
		return false
	}
	l.counts[ip]++
	l.total++
	return true
}

// RegistrationToken 将随机数和到期时间签名；Cookie 与请求头必须同时携带该值。
func (s *Service) RegistrationToken() (string, error) {
	var payload [40]byte
	if _, err := rand.Read(payload[:32]); err != nil {
		return "", err
	}
	binary.BigEndian.PutUint64(payload[32:], uint64(time.Now().Add(registrationTokenLifetime).Unix()))
	mac := hmac.New(sha256.New, s.registrationKey[:])
	mac.Write(payload[:])
	return base64.RawURLEncoding.EncodeToString(payload[:]) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil)), nil
}

func (s *Service) ValidRegistrationToken(token string) bool {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || len(payload) != 40 {
		return false
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || len(signature) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, s.registrationKey[:])
	mac.Write(payload)
	expires := int64(binary.BigEndian.Uint64(payload[32:]))
	return hmac.Equal(signature, mac.Sum(nil)) && expires > time.Now().Unix() && expires <= time.Now().Add(registrationTokenLifetime).Unix()
}

func (s *Service) Register(ctx context.Context, username, password string, role Role, ip, requestID string) (RegistrationResult, error) {
	if !usernameSyntax.MatchString(username) || !validPassword(password) || (role != Auditor && role != Analyst) {
		return RegistrationResult{}, ErrInput
	}
	if !s.registrationLimits.allow(ip, time.Now()) {
		return RegistrationResult{}, ErrRateLimited
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return RegistrationResult{}, ErrRateLimited
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), passwordCost)
	if err != nil {
		return RegistrationResult{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return RegistrationResult{}, err
	}
	defer tx.Rollback()
	var admins int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE role='admin' AND enabled=1`).Scan(&admins); err != nil {
		return RegistrationResult{}, err
	}
	if admins == 0 {
		return RegistrationResult{}, ErrRegistrationUnavailable
	}
	var requireApproval bool
	if err := tx.QueryRowContext(ctx, `SELECT require_approval FROM registration_settings WHERE id=1`).Scan(&requireApproval); err != nil {
		return RegistrationResult{}, err
	}
	status := RegistrationResult{Status: "active"}
	if requireApproval {
		status.Status = "pending"
	}
	id, now := rand.Text(), time.Now().UnixMicro()
	result, err := tx.ExecContext(ctx, `INSERT INTO users(id,username,password_hash,role,enabled,registration_pending,created_at) VALUES(?,?,?,?,?,?,?) ON CONFLICT(username) DO NOTHING`, id, username, string(hash), role, !requireApproval, requireApproval, now)
	if err != nil {
		return RegistrationResult{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return RegistrationResult{}, err
	}
	if count != 1 {
		return RegistrationResult{}, ErrConflict
	}
	if err := userAudit(ctx, tx, id, id, "users.register", requestID, map[string]any{"username": username, "role": role, "enabled": !requireApproval, "registration_pending": requireApproval}); err != nil {
		return RegistrationResult{}, err
	}
	return status, tx.Commit()
}
