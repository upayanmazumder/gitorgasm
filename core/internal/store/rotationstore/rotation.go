// Package rotationstore owns privileged session encryption-key rotation queries.
package rotationstore

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// Count includes locked rows so a temporarily unavailable batch is not completion.
func Count(ctx context.Context, q store.DBTX, activeVersion int16) (int64, error) {
	var count int64
	err := q.QueryRow(ctx, `SELECT count(*) FROM sessions WHERE key_version <> $1`, activeVersion).Scan(&count)
	return count, err
}

// RotateBatch reseals both credentials atomically, skipping sessions currently in use.
// An unknown key or invalid ciphertext rolls back the entire batch without deleting sessions.
func RotateBatch(ctx context.Context, pool *pgxpool.Pool, keyring *secure.Keyring, batchSize int) (int, error) {
	if batchSize <= 0 {
		return 0, errors.New("rotation batch size must be positive")
	}
	rotated := 0
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id_hash, user_id, key_version, github_token_sealed, github_refresh_sealed
			FROM sessions WHERE key_version <> $1
			ORDER BY id_hash LIMIT $2 FOR UPDATE SKIP LOCKED`, keyring.Version(), batchSize)
		if err != nil {
			return err
		}
		type session struct {
			hash           []byte
			userID         int64
			version        int16
			token, refresh []byte
		}
		sessions := make([]session, 0, batchSize)
		for rows.Next() {
			var s session
			if err := rows.Scan(&s.hash, &s.userID, &s.version, &s.token, &s.refresh); err != nil {
				rows.Close()
				return err
			}
			sessions = append(sessions, s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, s := range sessions {
			aad := []byte(strconv.FormatInt(s.userID, 10))
			token, err := keyring.Open(s.version, s.token, aad)
			if err != nil {
				return errors.New("cannot decrypt session credentials for rotation")
			}
			var refresh []byte
			if s.refresh != nil {
				plaintext, err := keyring.Open(s.version, s.refresh, aad)
				if err != nil {
					return errors.New("cannot decrypt session credentials for rotation")
				}
				refresh = keyring.Seal(plaintext, aad)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE sessions SET key_version = $2, github_token_sealed = $3, github_refresh_sealed = $4
				WHERE id_hash = $1`, s.hash, keyring.Version(), keyring.Seal(token, aad), refresh); err != nil {
				return err
			}
			rotated++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return rotated, nil
}
