package collection

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDirectConnectionLifecycle(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	logfile := filepath.Join(dir, "ssh.log")
	s, _, cfg := setupSFTPCollection(t, dir, logfile, filepath.Join(dir, "generation"))
	if err := os.Remove(filepath.Join(dir, "sources.json")); err != nil {
		t.Fatal(err)
	}
	restart := func(allowed string) {
		t.Helper()
		var err error
		s, err = NewService(s.db, s.datasets, dir, allowed)
		if err != nil {
			t.Fatal(err)
		}
	}
	restart(cfg.Address)
	opts := s.ConnectionOptions()
	if len(opts.Hosts) != 1 || len(opts.Clients) != 1 || len(opts.Targets) != 1 {
		t.Fatal(opts)
	}
	in := Input{Name: "lab", Format: "ssh_rfc3339", Interval: 60, Connection: &cfg.Connection}
	create := func() (Source, error) { return s.Create(ctx, "", in, "admin", "create", "direct-create") }
	src, err := create()
	if err != nil {
		t.Fatal(err)
	}
	replay, err := create()
	if err != nil || replay.ID != src.ID {
		t.Fatal(replay, err)
	}
	in.Interval = 90
	if _, err := create(); !errors.Is(err, ErrIdempotency) {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "", in, "admin", "create", "another-create"); !errors.Is(err, ErrBound) {
		t.Fatal(err)
	}
	restart(cfg.Address)
	managed, err := s.GetManaged(ctx, src.ID)
	if err != nil || managed.Connection == nil || *managed.Connection != cfg.Connection {
		t.Fatal(managed, err)
	}
	public, err := s.Get(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(public)
	var stored string
	if err := s.db.QueryRow("SELECT response_json || (SELECT group_concat(change_json) FROM audit_logs) FROM collection_requests").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{cfg.Address, cfg.LogPath, cfg.PrivateKeyFile, "PRIVATE KEY"} {
		if strings.Contains(string(raw)+stored, value) {
			t.Fatal("连接设置泄露")
		}
	}
	if _, err := s.Submit(ctx, src.ID, "test", 1, "admin", "test", "preview-direct"); err != nil {
		t.Fatal(err)
	}
	update := func(version int64) (Source, error) { return s.Update(ctx, src.ID, "", in, version, "admin", "edit") }
	if _, err := update(1); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	run := func() job {
		t.Helper()
		j, err := s.claim(ctx)
		if err != nil || j.Attempt.ID == "" {
			t.Fatal(j, err)
		}
		if err := s.process(ctx, j); err != nil {
			t.Fatal(err)
		}
		return j
	}
	writeTestFile(t, logfile, []byte("one\n"))
	run()
	in.Enabled = true
	src, err = update(1)
	if err != nil || src.NextOffset != 0 {
		t.Fatal(src, err)
	}
	run()
	in.Connection.AllowHandoff = true
	src, err = update(2)
	if err != nil || src.NextOffset != 4 {
		t.Fatal(src, err)
	}
	restart(cfg.Address)
	writeTestFile(t, logfile, []byte("one\ntwo\n"))
	if _, err := s.Submit(ctx, src.ID, "retry", 3, "admin", "retry", "retry-direct"); err != nil {
		t.Fatal(err)
	}
	j := run()
	if a, err := s.Attempt(ctx, src.ID, j.Attempt.ID, false); err != nil || a.Consumed != 4 {
		t.Fatal(a, err)
	}
	in.Connection.LogPath += ".new"
	if _, err := update(2); !errors.Is(err, ErrVersion) {
		t.Fatal(err)
	}
	if _, err := update(3); !errors.Is(err, ErrReplace) {
		t.Fatal(err)
	}
	in.Replace = true
	if _, err := update(3); !errors.Is(err, ErrReplace) {
		t.Fatal(err)
	}
	in.Enabled = false
	if _, err := s.db.Exec("CREATE TRIGGER fail_new BEFORE INSERT ON log_sources BEGIN SELECT RAISE(ABORT,'failed'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := update(3); err == nil {
		t.Fatal("替换失败时应回滚")
	}
	if old, err := s.Get(ctx, src.ID); err != nil || !old.Enabled || old.Version != 3 {
		t.Fatal(old, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_new"); err != nil {
		t.Fatal(err)
	}
	next, err := update(3)
	if err != nil || next.ID == src.ID || next.Enabled || next.NextOffset != 0 {
		t.Fatal(next, err)
	}
	if old, err := s.Get(ctx, src.ID); err != nil || old.Health != "deleted" || old.NextOffset != 8 {
		t.Fatal(old, err)
	}
	restart("")
	if _, err := s.Submit(ctx, next.ID, "test", 1, "admin", "test", "test-revoked"); err != nil {
		t.Fatal(err)
	}
	denied, err := s.claim(ctx)
	if err != nil || !errors.Is(s.process(ctx, denied), problem("SOURCE_CONFIG_INVALID")) {
		t.Fatal("重启后仍使用已撤销的授权", err)
	}
}

func TestConnectionValidationAndManifestEdit(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	s, _, cfg := setupSFTPCollection(t, dir, filepath.Join(dir, "ssh.log"), filepath.Join(dir, "generation"))
	in := Input{Name: "lab", Format: "ssh_rfc3339", Interval: 60}
	src, err := s.Create(ctx, cfg.Ref, in, "admin", "create", "from-manifest")
	if err != nil {
		t.Fatal(err)
	}
	in.Connection = &cfg.Connection
	update := func() (Source, error) { return s.Update(ctx, src.ID, "", in, 1, "admin", "update") }
	if _, err := update(); err == nil {
		t.Fatal("未显式授权时不应接受手动配置")
	}
	if _, err := loadAccess(dir, "example.invalid:22"); err == nil {
		t.Fatal("不应允许域名")
	}
	s, err = NewService(s.db, s.datasets, dir, "192.0.2.0/24:22,[2001:db8::/64]:22,"+cfg.Address)
	if err != nil {
		t.Fatal(err)
	}
	if view, err := s.GetManaged(ctx, src.ID); err != nil || view.Connection == nil || *view.Connection != cfg.Connection {
		t.Fatal(view, err)
	}
	for _, address := range []string{"192.0.2.3:22", "[2001:db8::1]:22"} {
		c := cfg.Connection
		c.Address = address
		if _, err := s.access.resolve(c); err != nil {
			t.Fatal(err)
		}
	}
	for _, change := range []func(*Connection){
		func(c *Connection) { c.Address = "192.0.2.1:2222" },
		func(c *Connection) { c.Address = "192.0.3.1:22" },
		func(c *Connection) { c.Address = "localhost:22" },
		func(c *Connection) { c.User = " " },
		func(c *Connection) { c.LogPath = "/dir/../log" },
		func(c *Connection) { c.GenerationPath = c.LogPath },
		func(c *Connection) { c.HostKeyFile = "../host.pub" },
		func(c *Connection) { c.PrivateKeyFile = "host.pub" },
	} {
		conn := cfg.Connection
		change(&conn)
		in.Connection = &conn
		var invalid *InputError
		if _, err := update(); !errors.As(err, &invalid) {
			t.Fatal(conn, err)
		}
	}
	cfg.AllowHandoff = true
	in.Connection = &cfg.Connection
	if _, err := update(); err != nil {
		t.Fatal(err)
	}
	if opts, err := s.Options(ctx); err != nil || len(opts) != 0 {
		t.Fatal(opts, err)
	}
	if view, err := s.GetManaged(ctx, src.ID); err != nil || !view.Connection.AllowHandoff {
		t.Fatal(view, err)
	}
}
