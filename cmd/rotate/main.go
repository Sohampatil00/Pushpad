package main

import (
	"context"
	"github.com/Sohampatil00/Pushpad/internal/auth"
	"github.com/Sohampatil00/Pushpad/internal/store"
	_ "github.com/jackc/pgx/v5/stdlib"
	"log"
	"os"
	"time"
)

func main() {
	current, previous := os.Getenv("ENCRYPTION_KEY"), os.Getenv("PREVIOUS_ENCRYPTION_KEY")
	if len(current) < 32 || previous == "" || previous == current || os.Getenv("DATABASE_URL") == "" {
		log.Fatal("configure DATABASE_URL, new ENCRYPTION_KEY and distinct PREVIOUS_ENCRYPTION_KEY")
	}
	repo, err := store.OpenPostgres("pgx", os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatal("database configuration error")
	}
	defer repo.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := auth.NewWithEncryptionKeys(nil, repo, current, previous).RotateStoredKeys(ctx, repo.DB); err != nil {
		log.Fatal("rotation failed, verify keys and database before retrying")
	}
	log.Print("OAuth and runtime environment key rotation committed")
}
