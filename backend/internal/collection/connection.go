package collection

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

var ErrReplace = errors.New("目标已变更，需确认保留旧主机历史并从头采集")

type target struct {
	network netip.Prefix
	port    uint16
	label   string
}

type access struct {
	targets []target
	hosts   map[string]ssh.PublicKey
	clients map[string]ssh.Signer
}

// 只有显式开放的网段和端口可由管理员配置。密钥按启动时的只读目录建立索引，
// 不使用浏览器传来的文件名打开本地文件。
func loadAccess(directory, allowed string) (access, error) {
	a := access{hosts: make(map[string]ssh.PublicKey), clients: make(map[string]ssh.Signer)}
	if allowed == "" {
		return a, nil
	}
	for _, raw := range strings.Split(allowed, ",") {
		raw = strings.TrimSpace(raw)
		host, port, err := net.SplitHostPort(raw)
		n, portErr := strconv.ParseUint(port, 10, 16)
		prefix, addrErr := netip.ParsePrefix(host)
		if addr, e := netip.ParseAddr(host); e == nil && addr.Zone() == "" {
			prefix, addrErr = addr.Prefix(addr.BitLen())
		}
		if err != nil || portErr != nil || n == 0 || addrErr != nil || prefix.Addr().Is4In6() {
			return a, errors.New("NETSENTINEL_SOURCE_TARGETS 须为逗号分隔的 IP 或网段及端口")
		}
		a.targets = append(a.targets, target{prefix.Masked(), uint16(n), raw})
	}
	files, err := os.ReadDir(directory)
	if err != nil {
		return a, errors.New("无法读取授权密钥目录")
	}
	clientPublic := make(map[string]bool)
	for _, file := range files {
		name := file.Name()
		if !file.Type().IsRegular() || name == "sources.json" || !validName(name) {
			continue
		}
		raw, err := readConfigFile(directory, name)
		if err != nil {
			continue
		}
		if signer, err := ssh.ParsePrivateKey(raw); err == nil {
			a.clients[name] = signer
			clientPublic[string(signer.PublicKey().Marshal())] = true
		} else if key, _, opts, rest, err := ssh.ParseAuthorizedKey(raw); err == nil && len(opts) == 0 && len(bytes.TrimSpace(rest)) == 0 {
			a.hosts[name] = key
		}
		clear(raw)
	}
	// 同目录的客户端公钥不是服务端身份，避免在下拉框中误选。
	for name, key := range a.hosts {
		if clientPublic[string(key.Marshal())] {
			delete(a.hosts, name)
		}
	}
	return a, nil
}

type ConnectionOptions struct {
	Targets []string `json:"targets"`
	Hosts   []string `json:"host_keys"`
	Clients []string `json:"client_keys"`
}

func (s *Service) ConnectionOptions() ConnectionOptions {
	targets := make([]string, 0, len(s.access.targets))
	for _, t := range s.access.targets {
		targets = append(targets, t.label)
	}
	// 空选项也是列表；保持 JSON 数组契约，避免调用方将 null 当作可遍历数组。
	return ConnectionOptions{targets, append([]string{}, slices.Sorted(maps.Keys(s.access.hosts))...),
		append([]string{}, slices.Sorted(maps.Keys(s.access.clients))...)}
}

func (e *entry) normalize() error {
	addr, err := netip.ParseAddrPort(e.Address)
	switch {
	case err != nil || addr.Port() == 0 || addr.Addr().Zone() != "" || addr.Addr().IsUnspecified() || addr.Addr().IsMulticast():
		return &InputError{"/connection/address"}
	case e.User == "" || len(e.User) > 64 || strings.ContainsAny(e.User, "\x00\r\n"):
		return &InputError{"/connection/user"}
	case !validRemotePath(e.LogPath):
		return &InputError{"/connection/log_path"}
	case !validRemotePath(e.GenerationPath) || e.LogPath == e.GenerationPath:
		return &InputError{"/connection/generation_path"}
	}
	e.Address = addr.String()
	identity, _ := json.Marshal([]string{e.Address, e.User, e.LogPath, e.GenerationPath})
	e.binding = digest(identity)
	return nil
}

func (a access) resolve(c Connection) (entry, error) {
	e := entry{Connection: c}
	if err := e.normalize(); err != nil {
		return e, err
	}
	addr := netip.MustParseAddrPort(e.Address)
	if !slices.ContainsFunc(a.targets, func(t target) bool {
		return t.port == addr.Port() && !addr.Addr().Is4In6() && t.network.Contains(addr.Addr())
	}) {
		return e, &InputError{"/connection/address"}
	}
	if !validName(c.User) {
		return e, &InputError{"/connection/user"}
	}
	e.hostKey = a.hosts[c.HostKeyFile]
	if e.hostKey == nil {
		return e, &InputError{"/connection/host_key_file"}
	}
	e.signer = a.clients[c.PrivateKeyFile]
	if e.signer == nil {
		return e, &InputError{"/connection/private_key_file"}
	}
	return e, nil
}

func (s *Service) connection(src Source) *Connection {
	if src.connection.Valid {
		var c Connection
		if json.Unmarshal([]byte(src.connection.String), &c) == nil {
			return &c
		}
	} else if e, ok := s.entries[src.ref]; ok && e.binding == src.binding {
		return &e.Connection
	}
	return nil
}

// 仅管理员详情使用。普通查询、审计和幂等响应不附带连接信息。
func (s *Service) GetManaged(ctx context.Context, id string) (Source, error) {
	src, err := s.Get(ctx, id)
	if err == nil && src.Health != "deleted" && len(s.access.targets) > 0 {
		src.Connection = s.connection(src)
	}
	return src, err
}

func (s *Service) configure(ctx context.Context, tx *sql.Tx, src *Source, ref string, input Input) error {
	var config entry
	if input.Connection != nil {
		if ref != "" {
			return &InputError{"/source_ref"}
		}
		e, err := s.access.resolve(*input.Connection)
		if err != nil {
			return err
		}
		config = e
		ref = "direct:" + src.ID
	} else if ref != "" {
		e, ok := s.entries[ref]
		if !ok || src.Health != "pending" {
			return &InputError{"/source_ref"}
		}
		config = e
	} else {
		if src.Health == "pending" && input.Enabled {
			return &InputError{"/source_ref"}
		}
		return nil
	}
	var busy, bound bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM collection_attempts WHERE source_id=? AND status IN ('queued','running')),
        EXISTS(SELECT 1 FROM log_sources WHERE id<>? AND source_ref NOT GLOB 'deleted:*' AND (source_ref=? OR binding_hash=?))`,
		src.ID, src.ID, ref, config.binding).Scan(&busy, &bound); err != nil {
		return err
	}
	if busy {
		return ErrBusy
	}
	if bound {
		return ErrBound
	}
	if src.Generation != "" && src.binding != config.binding {
		return ErrReplace
	}
	if input.Connection != nil {
		raw, err := json.Marshal(config.Connection)
		if err != nil {
			return err
		}
		src.connection = sql.NullString{String: string(raw), Valid: true}
	}
	src.ref, src.binding = ref, config.binding
	return nil
}
