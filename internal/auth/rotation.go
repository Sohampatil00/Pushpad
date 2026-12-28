package auth

import (
	"context"
	"database/sql"
	"fmt"
)

// RotateStoredKeys rewraps every encrypted record in a single transaction.
// Run with writers stopped, after a backup and before retiring the old key.
func (s *Service) RotateStoredKeys(ctx context.Context, db *sql.DB) error {
	if len(s.key) == 0 || len(s.previousKey) == 0 {
		return fmt.Errorf("both current and previous keys required")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, pair := range [][2]string{{"oauth_accounts", "access_token_ciphertext"}, {"projects", "environment"}, {"deployments", "environment"}} {
		table, col := pair[0], pair[1]
		rows, err := tx.QueryContext(ctx, "SELECT id,"+col+" FROM "+table+" WHERE "+col+" IS NOT NULL FOR UPDATE")
		if err != nil {
			return err
		}
		values := map[string][]byte{}
		for rows.Next() {
			var id string
			var data []byte
			if err := rows.Scan(&id, &data); err != nil {
				rows.Close()
				return err
			}
			values[id] = data
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		for id, value := range values {
			plain, err := s.decrypt(value)
			if err != nil {
				return err
			}
			wrapped, err := s.encrypt(plain)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE "+table+" SET "+col+"=$1 WHERE id=$2", wrapped, id); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
