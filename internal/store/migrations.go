package store

import (
	"context"
	"fmt"
	"path/filepath"
)

// MigrateAll applies ordered, idempotent migrations from the application directory.
func MigrateAll(ctx context.Context, repo Repository, directory string) error {
	paths, err := filepath.Glob(filepath.Join(directory, "*.sql"))
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return fmt.Errorf("no database migrations in %s", directory)
	}
	for _, path := range paths {
		if err := repo.Migrate(ctx, path); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
	}
	return nil
}
