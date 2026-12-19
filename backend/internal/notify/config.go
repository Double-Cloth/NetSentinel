package notify

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

var (
	ErrInput       = errors.New("通知参数无效")
	ErrPermission  = errors.New("仅启用的管理员可管理通知")
	ErrConflict    = errors.New("配置或投递状态已变化，请刷新后重试")
	ErrUnavailable = errors.New("通知密钥未配置或无法解密配置")
	ErrDisabled    = errors.New("飞书通知已停用")
	ErrNotFound    = errors.New("通知投递不存在")
)

type Service struct {
	db     *sql.DB
	aead   cipher.AEAD
	origin string
	send   func(context.Context, credentials, string, time.Time) outcome
	now    func() time.Time
}

// NewService 接受标准 Base64 编码的 32 字节环境密钥。
func NewService(db *sql.DB, key, publicOrigin string) (*Service, error) {
	s := &Service{db: db, origin: publicOrigin, send: newFeishuSender(nil).send, now: time.Now}
	if key == "" {
		return s, nil
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(raw) != 32 {
		return nil, errors.New("NETSENTINEL_NOTIFICATION_KEY 需要 Base64 编码的 32 字节密钥")
	}
	block, err := aes.NewCipher(raw)
	clear(raw)
	if err != nil {
		return nil, err
	}
	s.aead, err = cipher.NewGCMWithRandomNonce(block)
	return s, err
}

var severityNames = map[string]string{"critical": "严重", "high": "高危", "medium": "中危", "low": "低危"}
var detectionNames = map[string]string{"count": "次数统计", "distinct": "去重统计", "sequence": "事件序列"}

type Scope struct {
	Severities     []string `json:"severities"`
	DetectionTypes []string `json:"detection_types"`
}

func validSelection(values []string, names map[string]string) bool {
	if len(values) == 0 || len(values) > len(names) {
		return false
	}
	for i, v := range values {
		if names[v] == "" || slices.Contains(values[:i], v) {
			return false
		}
	}
	return true
}

type Config struct {
	Scope
	Revision         int64  `json:"revision"`
	Enabled          bool   `json:"enabled"`
	Configured       bool   `json:"configured"`
	SecretConfigured bool   `json:"secret_configured"`
	KeyAvailable     bool   `json:"key_available"`
	Webhook          string `json:"webhook_masked,omitempty"`
}

type ConfigUpdate struct {
	Scope
	Revision    *int64 `json:"revision"`
	Enabled     *bool  `json:"enabled"`
	Webhook     string `json:"webhook"`
	Secret      string `json:"secret"`
	ClearSecret bool   `json:"clear_secret"`
}

type configReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func currentConfig(ctx context.Context, db configReader) (Config, []byte, error) {
	var cfg Config
	var sealed []byte
	var levels, types string
	err := db.QueryRowContext(ctx, `SELECT revision,enabled,has_webhook,has_secret,sealed,severities,detection_types
		FROM notification_configs ORDER BY revision DESC LIMIT 1`).
		Scan(&cfg.Revision, &cfg.Enabled, &cfg.Configured, &cfg.SecretConfigured, &sealed, &levels, &types)
	if errors.Is(err, sql.ErrNoRows) {
		cfg.Scope = Scope{[]string{"critical", "high"}, []string{"count", "distinct", "sequence"}}
		return cfg, nil, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(levels), &cfg.Severities)
	}
	if err == nil {
		err = json.Unmarshal([]byte(types), &cfg.DetectionTypes)
	}
	return cfg, sealed, err
}

func (s *Service) viewConfig(cfg Config) Config {
	cfg.KeyAvailable = s.aead != nil
	if cfg.Configured {
		cfg.Webhook = "https://open.feishu.cn/open-apis/bot/v2/hook/••••"
	}
	return cfg
}

func (s *Service) Config(ctx context.Context) (Config, error) {
	cfg, sealed, err := currentConfig(ctx, s.db)
	if err != nil {
		return Config{}, err
	}
	cfg = s.viewConfig(cfg)
	if cfg.KeyAvailable && cfg.Revision != 0 {
		_, err := s.open(cfg.Revision, sealed)
		cfg.KeyAvailable = err == nil
	}
	return cfg, nil
}

func (s *Service) UpdateConfig(ctx context.Context, actor, requestID string, in ConfigUpdate) (Config, error) {
	if in.Revision == nil || *in.Revision < 0 || in.Enabled == nil ||
		(in.Webhook != "" && !validWebhook(in.Webhook)) || len(in.Secret) > 256 ||
		(in.ClearSecret && in.Secret != "") {
		return Config{}, ErrInput
	}
	if s.aead == nil {
		return Config{}, ErrUnavailable
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Config{}, err
	}
	defer tx.Rollback()
	if err := requireAdmin(ctx, tx, actor); err != nil {
		return Config{}, err
	}
	cfg, sealed, err := currentConfig(ctx, tx)
	if err != nil {
		return Config{}, err
	}
	if *in.Revision != cfg.Revision {
		return Config{}, ErrConflict
	}
	if in.Severities != nil {
		cfg.Severities = in.Severities
	}
	if in.DetectionTypes != nil {
		cfg.DetectionTypes = in.DetectionTypes
	}
	if !validSelection(cfg.Severities, severityNames) || !validSelection(cfg.DetectionTypes, detectionNames) {
		return Config{}, ErrInput
	}
	var creds credentials
	if cfg.Revision != 0 {
		creds, err = s.open(cfg.Revision, sealed)
		if err != nil {
			return Config{}, err
		}
	}
	if in.Webhook != "" {
		creds.Webhook = in.Webhook
	}
	if in.Secret != "" || in.ClearSecret {
		creds.Secret = in.Secret
	}
	if *in.Enabled && creds.Webhook == "" {
		return Config{}, ErrInput
	}
	cfg.Revision++
	cfg.Enabled, cfg.Configured, cfg.SecretConfigured = *in.Enabled, creds.Webhook != "", creds.Secret != ""
	raw, err := json.Marshal(creds)
	if err != nil {
		return Config{}, err
	}
	sealed = s.aead.Seal(nil, nil, raw, configAAD(cfg.Revision))
	clear(raw)
	levels, _ := json.Marshal(cfg.Severities)
	types, _ := json.Marshal(cfg.DetectionTypes)
	if err := repository.ExecRows(ctx, tx, 1, `INSERT INTO notification_configs
		(revision,enabled,sealed,has_webhook,has_secret,public_origin,severities,detection_types) VALUES(?,?,?,?,?,?,?,?)`,
		cfg.Revision, cfg.Enabled, sealed, cfg.Configured, cfg.SecretConfigured, s.origin, string(levels), string(types)); err != nil {
		return Config{}, err
	}
	id := strconv.FormatInt(cfg.Revision, 10)
	if err := audit(ctx, tx, actor, "notification.config", "notification_config", id, requestID,
		map[string]any{"revision": cfg.Revision, "enabled": cfg.Enabled, "configured": cfg.Configured, "secret_configured": cfg.SecretConfigured, "scope": cfg.Scope}); err != nil {
		return Config{}, err
	}
	return s.viewConfig(cfg), tx.Commit()
}

func configAAD(revision int64) []byte {
	return []byte("netsentinel/feishu/" + strconv.FormatInt(revision, 10))
}

func (s *Service) open(revision int64, sealed []byte) (credentials, error) {
	if s.aead == nil {
		return credentials{}, ErrUnavailable
	}
	raw, err := s.aead.Open(nil, nil, sealed, configAAD(revision))
	if err != nil {
		return credentials{}, ErrUnavailable
	}
	defer clear(raw)
	var creds credentials
	if err := json.Unmarshal(raw, &creds); err != nil {
		return credentials{}, ErrUnavailable
	}
	return creds, nil
}

func requireAdmin(ctx context.Context, tx *sql.Tx, id string) error {
	var allowed bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=? AND role='admin' AND enabled=1)`, id).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return ErrPermission
	}
	return nil
}

func audit(ctx context.Context, tx *sql.Tx, actor, action, kind, id, requestID string, change any) error {
	raw, err := json.Marshal(change)
	if err != nil {
		return err
	}
	err = repository.ExecRows(ctx, tx, 1, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
		VALUES(?,?,?,?,?,?,?,'success',?)`, rand.Text(), actor, action, kind, id, requestID, string(raw), time.Now().UnixMicro())
	return err
}
