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
	"github.com/upayanmazumder/gitorgasm/core/internal/store/rotationstore/rotationstoredb"
)

var queries = rotationstoredb.New()

// Count includes locked rows so a temporarily unavailable batch is not completion.
func Count(ctx context.Context, q store.DBTX, activeVersion int16) (int64, error) {
	return queries.CountSessionsNotOnKey(ctx, q, activeVersion)
}

// RotateBatch reseals both credentials atomically, skipping sessions currently in use.
// An unknown key or invalid ciphertext rolls back the entire batch without deleting sessions.
func RotateBatch(ctx context.Context, pool *pgxpool.Pool, keyring *secure.Keyring, batchSize int) (int, error) {
	if batchSize <= 0 {
		return 0, errors.New("rotation batch size must be positive")
	}
	rotated := 0
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		sessions, err := queries.LockSessionsForRotation(ctx, tx, rotationstoredb.LockSessionsForRotationParams{
			ActiveVersion: keyring.Version(), BatchSize: int64(batchSize)})
		if err != nil {
			return err
		}
		for _, s := range sessions {
			aad := []byte(strconv.FormatInt(s.UserID, 10))
			token, err := keyring.Open(s.KeyVersion, s.GithubTokenSealed, aad)
			if err != nil {
				return errors.New("cannot decrypt session credentials for rotation")
			}
			var refresh []byte
			if s.GithubRefreshSealed != nil {
				plaintext, err := keyring.Open(s.KeyVersion, s.GithubRefreshSealed, aad)
				if err != nil {
					clear(token)
					return errors.New("cannot decrypt session credentials for rotation")
				}
				refresh = keyring.Seal(plaintext, aad)
				clear(plaintext)
			}
			sealedToken := keyring.Seal(token, aad)
			clear(token)
			if err := queries.ResealSession(ctx, tx, rotationstoredb.ResealSessionParams{
				IDHash: s.IDHash, KeyVersion: keyring.Version(), GithubTokenSealed: sealedToken, GithubRefreshSealed: refresh}); err != nil {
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
