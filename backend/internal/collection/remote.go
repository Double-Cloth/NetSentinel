package collection

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const maxConfigBytes = 64 * 1024

var referenceSyntax = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}$")
var generationSyntax = regexp.MustCompile("^[A-Za-z0-9_-]{1,64}\\n?$")

type entry struct {
	Ref            string `json:"ref"`
	Label          string `json:"label"`
	Address        string `json:"address"`
	User           string `json:"user"`
	LogPath        string `json:"log_path"`
	GenerationPath string `json:"generation_path"`
	AllowHandoff   bool   `json:"allow_generation_handoff,omitempty"`
	HostKeyFile    string `json:"host_key_file"`
	PrivateKeyFile string `json:"private_key_file"`
	binding        string
	hostKey        ssh.PublicKey
	signer         ssh.Signer
}

func loadEntries(directory string) (map[string]entry, error) {
	result := make(map[string]entry)
	if directory == "" {
		return result, nil
	}
	raw, err := readConfigFile(directory, "sources.json")
	if err != nil {
		return nil, errors.New("无法读取授权来源清单")
	}
	var configs []entry
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&configs) != nil || decoder.Decode(new(any)) != io.EOF || len(configs) > 32 {
		return nil, errors.New("授权来源清单格式无效")
	}
	for _, config := range configs {
		addr, addrErr := netip.ParseAddrPort(config.Address)
		_, duplicate := result[config.Ref]
		if duplicate || !referenceSyntax.MatchString(config.Ref) || !validName(config.Label) ||
			config.User == "" || len(config.User) > 64 || strings.ContainsAny(config.User, "\x00\r\n") ||
			addrErr != nil || addr.Port() == 0 || addr.Addr().Zone() != "" || addr.Addr().IsUnspecified() || addr.Addr().IsMulticast() ||
			!validRemotePath(config.LogPath) || !validRemotePath(config.GenerationPath) || config.LogPath == config.GenerationPath {
			return nil, errors.New("授权条目重复或目标参数无效")
		}
		config.Address = addr.String()
		public, err := readConfigFile(directory, config.HostKeyFile)
		if err != nil {
			return nil, errors.New("无法读取授权来源的固定主机公钥")
		}
		hostKey, _, options, rest, err := ssh.ParseAuthorizedKey(public)
		if err != nil || len(options) != 0 || len(bytes.TrimSpace(rest)) != 0 {
			return nil, errors.New("授权来源的固定主机公钥无效")
		}
		private, err := readConfigFile(directory, config.PrivateKeyFile)
		if err != nil {
			return nil, errors.New("无法读取授权来源的客户端密钥")
		}
		signer, parseErr := ssh.ParsePrivateKey(private)
		clear(private)
		if parseErr != nil {
			return nil, errors.New("授权来源的客户端密钥无效")
		}
		config.hostKey, config.signer = hostKey, signer
		identity, _ := json.Marshal([]string{config.Address, config.User, config.LogPath, config.GenerationPath})
		config.binding = digest(identity)
		result[config.Ref] = config
	}
	return result, nil
}

func readConfigFile(directory, name string) ([]byte, error) {
	if name == "" || name == "." || name == ".." || name != filepath.Base(name) || strings.ContainsAny(name, "/\\:") {
		return nil, errors.New("授权文件名无效")
	}
	filename := filepath.Join(directory, name)
	info, err := os.Lstat(filename)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigBytes {
		return nil, errors.New("授权文件必须是有界普通文件")
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxConfigBytes+1))
	if err != nil || len(raw) > maxConfigBytes {
		return nil, errors.New("授权文件超限或读取失败")
	}
	return raw, nil
}

func validRemotePath(name string) bool {
	return len(name) <= 1024 && path.IsAbs(name) && path.Clean(name) == name && name != "/" && !strings.ContainsAny(name, "\x00\r\n\\")
}

func digest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type remoteFile interface {
	ReadAt([]byte, int64) (int, error)
	Stat() (os.FileInfo, error)
	Close() error
}

type remoteReader interface {
	OpenRegular(string) (remoteFile, error)
	Close()
}

type sftpReader struct {
	client     *sftp.Client
	connection *ssh.Client
	stop       func() bool
}

func dialRemote(ctx context.Context, config entry) (remoteReader, error) {
	handshake, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var dialer net.Dialer
	socket, err := dialer.DialContext(handshake, "tcp", config.Address)
	if err != nil {
		return nil, remoteError(handshake, err, "SOURCE_UNREACHABLE")
	}
	stop := context.AfterFunc(ctx, func() { socket.Close() })
	ok := false
	defer func() {
		if !ok {
			stop()
			socket.Close()
		}
	}()
	deadline, _ := handshake.Deadline()
	if err := socket.SetDeadline(deadline); err != nil {
		return nil, problem("SOURCE_UNREACHABLE")
	}
	hostMismatch := false
	checkHost := ssh.FixedHostKey(config.hostKey)
	transport, channels, requests, err := ssh.NewClientConn(socket, config.Address, &ssh.ClientConfig{
		User: config.User, Auth: []ssh.AuthMethod{ssh.PublicKeys(config.signer)},
		HostKeyCallback: func(host string, remote net.Addr, key ssh.PublicKey) error {
			err := checkHost(host, remote, key)
			hostMismatch = err != nil
			return err
		},
	})
	if err != nil {
		switch {
		case hostMismatch:
			return nil, problem("SOURCE_HOST_KEY_MISMATCH")
		case strings.Contains(err.Error(), "unable to authenticate"):
			return nil, problem("SOURCE_AUTH_FAILED")
		default:
			return nil, remoteError(handshake, err, "SOURCE_UNREACHABLE")
		}
	}
	client := ssh.NewClient(transport, channels, requests)
	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		return nil, remoteError(handshake, err, "SOURCE_UNREACHABLE")
	}
	deadline, _ = ctx.Deadline()
	if err := socket.SetDeadline(deadline); err != nil {
		return nil, problem("SOURCE_UNREACHABLE")
	}
	ok = true
	return &sftpReader{client: sftpClient, connection: client, stop: stop}, nil
}

func (r *sftpReader) OpenRegular(name string) (remoteFile, error) {
	// 逐级拒绝符号链接；部署端隔离账号同时限制 TOCTOU 下的可读范围。
	parts := strings.Split(strings.TrimPrefix(name, "/"), "/")
	current := "/"
	for i, component := range parts {
		current = path.Join(current, component)
		info, err := r.client.Lstat(current)
		if err != nil {
			return nil, err
		}
		if i+1 == len(parts) {
			if !info.Mode().IsRegular() {
				return nil, problem("SOURCE_PATH_DENIED")
			}
		} else if !info.IsDir() {
			return nil, problem("SOURCE_PATH_DENIED")
		}
	}
	file, err := r.client.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		if err != nil {
			return nil, err
		}
		return nil, problem("SOURCE_PATH_DENIED")
	}
	return file, nil
}

func (r *sftpReader) Close() {
	r.stop()
	r.connection.Close()
	r.client.Close()
}

func remoteError(ctx context.Context, err error, fallback string) error {
	var p problem
	if errors.As(err, &p) {
		return p
	}
	var network net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || (errors.As(err, &network) && network.Timeout()) {
		return problem("SOURCE_TIMEOUT")
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return problem("SOURCE_INTERRUPTED")
	}
	if errors.Is(err, os.ErrPermission) {
		return problem("SOURCE_PATH_DENIED")
	}
	return problem(fallback)
}
