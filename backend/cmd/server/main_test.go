package main

import (
	"errors"
	"log/slog"
	"net"
	"path/filepath"
	"testing"

	"github.com/Double-Cloth/NetSentinel/backend/internal/config"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func TestBusyAddressStopsBeforeRecovery(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	cfg := config.Config{Address: occupied.Addr().String(), DataDir: t.TempDir()}
	store, err := repository.Open(t.Context(), filepath.Join(cfg.DataDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	err = serve(t.Context(), t.Context(), cfg, store, slog.Default())
	var network *net.OpError
	if !errors.As(err, &network) || network.Op != "listen" {
		t.Fatalf("应在监听阶段拒绝启动: %v", err)
	}
	var n int
	if err := store.DB.QueryRow("SELECT count(*) FROM rule_versions").Scan(&n); err != nil || n != 0 {
		t.Fatalf("监听失败时不应安装默认规则: %d, %v", n, err)
	}
}
