package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/agent"
	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/api"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
	"github.com/Double-Cloth/NetSentinel/backend/internal/config"
	"github.com/Double-Cloth/NetSentinel/backend/internal/dataset"
	"github.com/Double-Cloth/NetSentinel/backend/internal/notify"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	if err := run(logger); err != nil {
		logger.Error("服务退出", "error", err.Error())
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	migrate := flag.Bool("migrate", false, "应用数据库迁移后退出")
	healthcheck := flag.Bool("healthcheck", false, "检查本地服务就绪状态后退出")
	initAdmin := flag.String("init-admin", "", "首次初始化指定管理员账号，从标准输入读取一行密码")
	flag.Parse()
	if (*migrate && *healthcheck) || (*initAdmin != "" && (*migrate || *healthcheck)) {
		return fmt.Errorf("migrate、healthcheck 与 init-admin 须单独使用")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if *healthcheck {
		return checkHealth(cfg.Address)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	store, err := repository.Open(startup, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer store.Close()
	if *migrate {
		if err := store.Migrate(startup); err != nil {
			return err
		}
		logger.Info("数据库迁移完成")
		return nil
	}
	if err := store.Ready(startup); err != nil {
		return fmt.Errorf("请先执行 server -migrate: %w", err)
	}
	if *initAdmin != "" {
		input := bufio.NewScanner(os.Stdin)
		input.Buffer(make([]byte, 256), 256)
		if !input.Scan() {
			return fmt.Errorf("请从标准输入提供一行有效密码")
		}
		if err := auth.BootstrapAdmin(startup, store.DB, *initAdmin, input.Text()); err != nil {
			return err
		}
		logger.Info("首个管理员已初始化")
		return nil
	}
	return serve(ctx, startup, cfg, store, logger)
}

func serve(ctx, startup context.Context, cfg config.Config, store *repository.Store, logger *slog.Logger) error {
	// 先确认本实例能监听，再恢复中断任务。重复启动失败不能改写仍在工作的实例。
	listener, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := repository.WritableDirectory(cfg.DataDir); err != nil {
		return err
	}
	identity, err := auth.NewService(store.DB)
	if err != nil {
		return err
	}
	analyses, err := analysis.NewService(startup, store.DB)
	if err != nil {
		return err
	}
	if err := analyses.InstallSSHDefaults(startup); err != nil {
		return err
	}
	if err := analyses.Recover(startup); err != nil {
		return err
	}
	datasets, err := dataset.NewService(store.DB, cfg.DataDir, analyses.EnqueueReady)
	if err != nil {
		return err
	}
	if err := datasets.RecoverRaw(startup); err != nil {
		return err
	}
	collector, err := collection.NewService(store.DB, datasets, cfg.SourcesDir, cfg.SourceTargets)
	if err != nil {
		return err
	}
	if err := collector.Recover(startup); err != nil {
		return err
	}
	notifications, err := notify.NewService(store.DB, os.Getenv("NETSENTINEL_NOTIFICATION_KEY"), cfg.PublicOrigin)
	if err != nil {
		return err
	}
	investigations := agent.New(store.DB, analyses, agent.Config{
		Enabled: os.Getenv("NETSENTINEL_AGENT_ENABLED") == "true",
		BaseURL: os.Getenv("NETSENTINEL_AGENT_BASE_URL"), Model: os.Getenv("NETSENTINEL_AGENT_MODEL"), APIKey: os.Getenv("NETSENTINEL_AGENT_API_KEY"),
	})
	if err := investigations.Recover(startup); err != nil {
		logger.Error("调查恢复失败，调查服务不可用")
		investigations = nil
	}
	changes := repository.NewChanges()
	handler := api.New(api.Dependencies{
		Changes:       changes,
		DatabaseReady: store.Ready, DirectoryReady: func() error { return repository.WritableDirectory(cfg.DataDir) },
		Logger: logger, Auth: identity, PublicOrigin: cfg.PublicOrigin, Datasets: datasets, Analysis: analyses, Collection: collector,
		Notifications: notifications, Agent: investigations,
	})
	workerCtx, cancelWorker := context.WithCancel(ctx)
	var workers sync.WaitGroup
	if investigations != nil {
		workers.Go(func() { investigations.Run(workerCtx) })
	}
	workers.Go(func() { store.WatchChanges(workerCtx, changes) })
	workers.Go(func() { analyses.Run(workerCtx, logger) })
	workers.Go(func() { collector.Run(workerCtx, logger) })
	workers.Go(func() { notifications.Run(workerCtx, logger) })
	defer func() { cancelWorker(); workers.Wait() }()
	server := &http.Server{Addr: cfg.Address, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	serveErrors := make(chan error, 1)
	go func() { serveErrors <- server.Serve(listener) }()
	logger.Info("服务已启动", "address", cfg.Address)
	select {
	case err := <-serveErrors:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		return nil
	}
}

func checkHealth(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	response, err := client.Get("http://" + net.JoinHostPort(host, port) + "/api/v1/health/ready")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("服务未就绪")
	}
	return nil
}
