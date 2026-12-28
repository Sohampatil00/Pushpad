package main

import (
	"context"
	"github.com/Sohampatil00/Pushpad/internal/auth"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/config"
	"github.com/Sohampatil00/Pushpad/internal/health"
	"github.com/Sohampatil00/Pushpad/internal/monitor"
	"github.com/Sohampatil00/Pushpad/internal/store"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	var repository store.Repository
	if cfg.StorageMode == "postgres" {
		repository, err = store.OpenPostgres(cfg.PostgresDriver, cfg.DatabaseURL)
	} else {
		repository, err = store.Open(cfg.DatabaseURL)
	}
	if err != nil {
		logger.Error("store connection failed", "error", err)
		os.Exit(1)
	}
	defer repository.Close()
	if err := store.MigrateAll(context.Background(), repository, "migrations"); err != nil {
		logger.Error("migration failed", "error", err)
		os.Exit(1)
	}
	service := &monitor.Service{Store: repository, Inspector: monitor.NewDockerInspector(), Health: &health.Checker{Host: cfg.RuntimeHost}, OwnerID: cfg.LocalUserID, HealthPort: 49152, HealthTimeout: time.Duration(cfg.HealthTimeoutSeconds) * time.Second, AutoRollbackEnabled: cfg.AutoRollbackEnabled, UnhealthyThreshold: cfg.UnhealthyThreshold}
	if cfg.Runtime == "kubernetes" {
		service.Inspector = monitor.NewKubernetesInspector(cfg.KubernetesNamespace)
		service.Health = nil
	}
	service.Capture = monitor.LogCollector(repository, auth.NewWithEncryptionKeys(nil, repository, cfg.EncryptionKey, cfg.PreviousEncryptionKey), cfg.Runtime, cfg.KubernetesNamespace)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	for {
		select {
		case <-ticker.C:
			count, err := service.RunOnce(context.Background())
			if err != nil {
				logger.Error("monitor iteration failed", "error", err)
			} else if count > 0 {
				logger.Info("runtime metrics collected", "samples", count)
			}
		case <-stop:
			return
		}
	}
}
