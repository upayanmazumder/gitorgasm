package identity

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity/identitydb"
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

var queries = identitydb.New()

// LookupSessionCredential does not fall back to another session for this user.
func LookupSessionCredential(ctx context.Context, q store.DBTX, userID int64, sessionHash []byte, now time.Time) (*SessionCredential, error) {
	row, err := queries.LookupCredential(ctx, q, identitydb.LookupCredentialParams{IDHash: sessionHash, UserID: userID, Now: now})
	if err != nil {
		return nil, credentialErr(err)
	}
	return credentialFromRow(row.ID, row.GithubID, row.Login, row.KeyVersion, row.GithubTokenSealed, row.GithubTokenExpiresAt,
		row.GithubRefreshSealed, row.GithubRefreshExpiresAt, row.TokenRefreshedAt, row.ExpiresAt), nil
}

// LockSessionCredential serializes rotations of this exact live session across processes.
func LockSessionCredential(ctx context.Context, tx pgx.Tx, userID int64, sessionHash []byte, now time.Time) (*SessionCredential, error) {
	// sqlc cannot express: SET LOCAL
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '2s'`); err != nil {
		return nil, err
	}
	row, err := queries.LockCredential(ctx, tx, identitydb.LockCredentialParams{IDHash: sessionHash, UserID: userID, Now: now})
	if err != nil {
		return nil, credentialErr(err)
	}
	return credentialFromRow(row.ID, row.GithubID, row.Login, row.KeyVersion, row.GithubTokenSealed, row.GithubTokenExpiresAt,
		row.GithubRefreshSealed, row.GithubRefreshExpiresAt, row.TokenRefreshedAt, row.ExpiresAt), nil
}

func credentialErr(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	return err
}

func credentialFromRow(userID, githubID int64, login string, keyVersion int16, token []byte, tokenExpires *time.Time,
	refresh []byte, refreshExpires, refreshedAt *time.Time, expiresAt time.Time) *SessionCredential {
	return &SessionCredential{
		UserID: userID, GitHubID: githubID, Login: login, KeyVersion: keyVersion,
		TokenSealed: token, TokenExpiresAt: tokenExpires, RefreshSealed: refresh,
		RefreshExpiresAt: refreshExpires, TokenRefreshedAt: refreshedAt, SessionExpiresAt: expiresAt,
	}
}

// ReplaceSessionTokens stores both rotated credentials while the caller holds the session lock.
func ReplaceSessionTokens(ctx context.Context, tx pgx.Tx, userID int64, sessionHash []byte, credential SessionCredential) error {
	n, err := queries.ReplaceSessionTokens(ctx, tx, identitydb.ReplaceSessionTokensParams{
		KeyVersion: credential.KeyVersion, GithubTokenSealed: credential.TokenSealed,
		GithubTokenExpiresAt: credential.TokenExpiresAt, GithubRefreshSealed: credential.RefreshSealed,
		GithubRefreshExpiresAt: credential.RefreshExpiresAt, TokenRefreshedAt: credential.TokenRefreshedAt,
		IDHash: sessionHash, UserID: userID,
	})
	if err == nil && n != 1 {
		return store.ErrNotFound
	}
	return err
}

// InvalidateSessionTokens prevents retrying a consumed refresh after an incomplete success.
func InvalidateSessionTokens(ctx context.Context, tx pgx.Tx, userID int64, sessionHash []byte, now time.Time) error {
	return queries.InvalidateSessionTokens(ctx, tx, identitydb.InvalidateSessionTokensParams{Now: now, IDHash: sessionHash, UserID: userID})
}
