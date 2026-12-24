package main

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/config"
	"github.com/Sohampatil00/Pushpad/internal/health"
	"github.com/Sohampatil00/Pushpad/internal/router"
	"github.com/Sohampatil00/Pushpad/internal/store"
	"github.com/Sohampatil00/Pushpad/internal/worker"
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
	if err := repository.Migrate(context.Background(), "migrations/001_initial_schema.sql"); err != nil {
		logger.Error("database is unavailable", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(context.Background(), "migrations/002_backfill_webhook_secrets.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(context.Background(), "migrations/003_runtime_metrics.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(context.Background(), "migrations/004_auth_sessions.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(context.Background(), "migrations/005_job_reliability.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	service := worker.DockerService(repository, cfg.GitHubSourceToken)
	if cfg.Runtime == "kubernetes" {
		service = worker.KubernetesService(repository, cfg.KubernetesNamespace, cfg.KubernetesRegistry, cfg.KubernetesGitHubSecret, cfg.KubernetesRegistrySecret)
	} else {
		service.Health = &health.Checker{Host: cfg.RuntimeHost}
	}
	service.MaxAttempts = cfg.MaxDeploymentAttempts
	if cfg.NginxEnabled && cfg.Runtime == "docker" {
		nginx := router.NewNginx(cfg.NginxConfigDir, cfg.NginxMainConfig)
		nginx.UpstreamHost = cfg.RuntimeHost
		if cfg.NginxContainerName != "" {
			nginx.Exec = func(ctx context.Context, name string, args ...string) ([]byte, error) {
				commandArgs := append([]string{"exec", cfg.NginxContainerName, name}, args...)
				return exec.CommandContext(ctx, "docker", commandArgs...).CombinedOutput()
			}
		}
		service.Router = nginx
	} else if cfg.NginxEnabled && cfg.Runtime == "kubernetes" {
		logger.Warn("nginx routing is not enabled for Kubernetes runtime; use an ingress adapter")
	}
	logger.Info("worker is ready", "storage_mode", cfg.StorageMode, "runtime", cfg.Runtime)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if processed, err := service.RunOnce(context.Background()); err != nil {
			logger.Error("worker iteration failed", "error", err)
		} else if processed {
			logger.Info("deployment job processed")
		}
		<-ticker.C
	}
}
