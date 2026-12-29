package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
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
	if err := store.MigrateAll(ctx, repository, "migrations"); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}

	previews := map[string]bool{}
	for _, projectID := range strings.Split(os.Getenv("PREVIEW_PROJECTS"), ",") {
		if projectID = strings.TrimSpace(projectID); projectID != "" {
			previews[projectID] = true
		}
	}
	var authService *auth.Service
	if cfg.GitHubClientID != "" && cfg.GitHubClientSecret != "" {
		client := github.NewHTTPClient(cfg.GitHubClientID, cfg.GitHubClientSecret, cfg.GitHubCallbackURL)
		client.PreviewEvents = len(previews) > 0
		authService = auth.NewWithEncryptionKeys(client, repository, cfg.EncryptionKey, cfg.PreviousEncryptionKey)
	}
	viewers, err := httpapi.ParseViewers(os.Getenv("PROJECT_VIEWERS"))
	if err != nil || (len(viewers) > 0 && authService == nil) {
		logger.Error("PROJECT_VIEWERS requires OAuth and project_uuid:user_uuid pairs")
		os.Exit(1)
	}
	handler := (&httpapi.Server{
		Viewers: viewers, PreviewProjects: previews,
		Vault: auth.NewWithEncryptionKeys(nil, repository, cfg.EncryptionKey, cfg.PreviousEncryptionKey),
		Store: repository, OwnerID: cfg.LocalUserID, BaseDomain: cfg.BaseDomain,
		Logger: logger, Auth: authService, WebhookBaseURL: cfg.GitHubWebhookBaseURL, SecureCookies: cfg.SecureCookies,
	}).Handler()
	server := &http.Server{Addr: cfg.HTTPAddr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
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
