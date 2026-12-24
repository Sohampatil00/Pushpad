package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/config"
	"github.com/Sohampatil00/Pushpad/internal/github"
	"github.com/Sohampatil00/Pushpad/internal/httpapi"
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

	ctx := context.Background()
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
	if err := repository.Migrate(ctx, "migrations/001_initial_schema.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(ctx, "migrations/002_backfill_webhook_secrets.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(ctx, "migrations/003_runtime_metrics.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(ctx, "migrations/004_auth_sessions.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	if err := repository.Migrate(ctx, "migrations/005_job_reliability.sql"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}

	var authService *auth.Service
	if cfg.GitHubClientID != "" && cfg.GitHubClientSecret != "" {
		authService = auth.NewWithEncryptionKeys(github.NewHTTPClient(cfg.GitHubClientID, cfg.GitHubClientSecret, cfg.GitHubCallbackURL), repository, cfg.EncryptionKey, cfg.PreviousEncryptionKey)
	}
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: (&httpapi.Server{Store: repository, OwnerID: cfg.LocalUserID, BaseDomain: cfg.BaseDomain, Logger: logger, Auth: authService, WebhookBaseURL: cfg.GitHubWebhookBaseURL, SecureCookies: cfg.SecureCookies}).Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		logger.Info("api listening", "addr", cfg.HTTPAddr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("api stopped", "error", err)
			os.Exit(1)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdownCtx)
}
