package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/config"
	"github.com/Sohampatil00/Pushpad/internal/deploy"
	"github.com/Sohampatil00/Pushpad/internal/health"
	"github.com/Sohampatil00/Pushpad/internal/router"
	"github.com/Sohampatil00/Pushpad/internal/runner"
	"github.com/Sohampatil00/Pushpad/internal/source"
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
	if err := store.MigrateAll(context.Background(), repository, "migrations"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	service := worker.DockerService(repository, cfg.GitHubSourceToken)
	if cfg.Runtime == "kubernetes" {
		service = worker.KubernetesService(repository, cfg.KubernetesNamespace, cfg.KubernetesRegistry, cfg.KubernetesGitHubSecret, cfg.KubernetesRegistrySecret)
	} else {
		service.Health = &health.Checker{Host: cfg.RuntimeHost}
		docker := service.Runtime.(*runner.Docker)
		docker.ScanImages = cfg.ImageScan == "trivy"
		docker.Builder = os.Getenv("BUILDX_BUILDER")
		docker.Network, docker.Host = cfg.DockerNetwork, cfg.RuntimeHost
		tokens := auth.NewWithEncryptionKeys(nil, repository, cfg.EncryptionKey, cfg.PreviousEncryptionKey)
		service.CheckoutForProject = func(ctx context.Context, project store.Project) (deploy.Source, error) {
			if project.OwnerID == cfg.LocalUserID {
				return source.NewGitWithToken(cfg.GitHubSourceToken), nil
			}
			token, err := tokens.TokenForUser(ctx, project.OwnerID)
			if err != nil {
				return nil, fmt.Errorf("project GitHub credentials unavailable")
			}
			return source.NewGitWithToken(token), nil
		}
	}
	service.Vault = auth.NewWithEncryptionKeys(nil, repository, cfg.EncryptionKey, cfg.PreviousEncryptionKey)
	service.MaxAttempts = cfg.MaxDeploymentAttempts
	service.ExecutionTimeout = time.Duration(cfg.BuildTimeoutSeconds+cfg.HealthTimeoutSeconds) * time.Second
	service.Lease = service.ExecutionTimeout + 2*time.Minute
	service.HealthTimeout = time.Duration(cfg.HealthTimeoutSeconds) * time.Second
	service.CPU, service.Memory = cfg.MaxCPU, fmt.Sprintf("%dMi", cfg.MaxMemoryMB)
	if cfg.Runtime == "docker" {
		service.Memory = fmt.Sprintf("%dm", cfg.MaxMemoryMB)
	}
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
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	nextMaintenance := time.Time{}
	for {
		if time.Now().After(nextMaintenance) {
			if err := service.Maintain(ctx); err != nil {
				logger.Error("maintenance failed", "error", err)
			}
			nextMaintenance = time.Now().Add(time.Minute)
		}
		if processed, err := service.RunOnce(ctx); err != nil {
			logger.Error("worker iteration failed", "error", err)
		} else if processed {
			logger.Info("deployment job processed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
