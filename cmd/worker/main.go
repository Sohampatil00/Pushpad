package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/Sohampatil00/Pushpad/internal/config"
	"github.com/Sohampatil00/Pushpad/internal/store"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	db, err := store.Open(cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	if err := db.Ping(context.Background()); err != nil {
		logger.Error("database is unavailable", "error", err)
		os.Exit(1)
	}
	logger.Info("worker foundation is ready", "message", "Docker build execution will be added in the next milestone")
}
