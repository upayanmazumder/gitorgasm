package identity

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// SessionCredential is internal credential material from one exact actor session.
// It must never be encoded into an HTTP response or queued job.
type SessionCredential struct {
	UserID           int64      `json:"-"`
	GitHubID         int64      `json:"-"`
	Login            string     `json:"-"`
	KeyVersion       int16      `json:"-"`
	TokenSealed      []byte     `json:"-"`
	TokenExpiresAt   *time.Time `json:"-"`
	RefreshSealed    []byte     `json:"-"`
	RefreshExpiresAt *time.Time `json:"-"`
	TokenRefreshedAt *time.Time `json:"-"`
	SessionExpiresAt time.Time  `json:"-"`
}

// LookupSessionCredential does not fall back to another session for this user.
func LookupSessionCredential(ctx context.Context, q store.DBTX, userID int64, sessionHash []byte, now time.Time) (*SessionCredential, error) {
	return lookupCredential(ctx, q, userID, sessionHash, now, "")
}

// LockSessionCredential serializes rotations of this exact live session across processes.
func LockSessionCredential(ctx context.Context, tx pgx.Tx, userID int64, sessionHash []byte, now time.Time) (*SessionCredential, error) {
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '2s'`); err != nil {
		return nil, err
	}
	return lookupCredential(ctx, tx, userID, sessionHash, now, " FOR UPDATE OF s")
}

func lookupCredential(ctx context.Context, q store.DBTX, userID int64, sessionHash []byte, now time.Time, lock string) (*SessionCredential, error) {
	var out SessionCredential
	err := q.QueryRow(ctx, `
		SELECT u.id,u.github_id,u.login,s.key_version,s.github_token_sealed,s.github_token_expires_at,
		       s.github_refresh_sealed,s.github_refresh_expires_at,s.token_refreshed_at,s.expires_at
		  FROM sessions s JOIN users u ON u.id=s.user_id
		 WHERE s.id_hash=$1 AND s.user_id=$2 AND s.expires_at>$3`+lock, sessionHash, userID, now).
		Scan(&out.UserID, &out.GitHubID, &out.Login, &out.KeyVersion, &out.TokenSealed, &out.TokenExpiresAt,
			&out.RefreshSealed, &out.RefreshExpiresAt, &out.TokenRefreshedAt, &out.SessionExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ReplaceSessionTokens stores both rotated credentials while the caller holds the session lock.
func ReplaceSessionTokens(ctx context.Context, tx pgx.Tx, userID int64, sessionHash []byte, credential SessionCredential) error {
	tag, err := tx.Exec(ctx, `
		UPDATE sessions
		   SET key_version=$3,github_token_sealed=$4,github_token_expires_at=$5,
		       github_refresh_sealed=$6,github_refresh_expires_at=$7,token_refreshed_at=$8
		 WHERE id_hash=$1 AND user_id=$2`, sessionHash, userID, credential.KeyVersion,
		credential.TokenSealed, credential.TokenExpiresAt, credential.RefreshSealed,
		credential.RefreshExpiresAt, credential.TokenRefreshedAt)
	if err == nil && tag.RowsAffected() != 1 {
		return store.ErrNotFound
	}
	return err
}

// InvalidateSessionTokens prevents retrying a consumed refresh after an incomplete success.
func InvalidateSessionTokens(ctx context.Context, tx pgx.Tx, userID int64, sessionHash []byte, now time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE sessions SET github_token_expires_at=$3,github_refresh_sealed=NULL,
		       github_refresh_expires_at=NULL
		 WHERE id_hash=$1 AND user_id=$2`, sessionHash, userID, now)
	return err
}
