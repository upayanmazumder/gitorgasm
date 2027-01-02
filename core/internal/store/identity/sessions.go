package identity

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity/identitydb"
)

// UpsertUser stores the GitHub identity and returns the internal user id.
func UpsertUser(ctx context.Context, q store.DBTX, u *models.User) (int64, error) {
	return queries.UpsertUser(ctx, q, identitydb.UpsertUserParams{GithubID: u.ID, Login: u.Login, Name: u.Name, AvatarUrl: &u.AvatarURL})
}

// NewSession is the data needed to create a session row.
type NewSession struct {
	IDHash           []byte
	UserID           int64
	KeyVersion       int16
	TokenSealed      []byte
	RefreshSealed    []byte
	TokenExpiresAt   *time.Time
	RefreshExpiresAt *time.Time
	TokenRefreshedAt *time.Time
	ExpiresAt        time.Time
}

// CreateSession inserts a session.
func CreateSession(ctx context.Context, q store.DBTX, s NewSession) error {
	return queries.CreateSession(ctx, q, identitydb.CreateSessionParams{
		IDHash: s.IDHash, UserID: s.UserID, KeyVersion: s.KeyVersion, GithubTokenSealed: s.TokenSealed,
		GithubRefreshSealed: s.RefreshSealed, GithubTokenExpiresAt: s.TokenExpiresAt, ExpiresAt: s.ExpiresAt,
		GithubRefreshExpiresAt: s.RefreshExpiresAt, TokenRefreshedAt: s.TokenRefreshedAt,
	})
}

// SessionUser is the authenticated principal resolved from a session cookie.
type SessionUser struct {
	UserID      int64   `json:"-"`
	SessionHash []byte  `json:"-"`
	GitHubID    int64   `json:"github_id"`
	Login       string  `json:"login"`
	Name        *string `json:"name"`
	AvatarURL   *string `json:"avatar_url"`
	// GrantsStale reports that GitHub has not confirmed the user's installation grants
	// through this session within the maximum age passed to LookupSession.
	GrantsStale bool `json:"-"`
}

// lookupSession updates last_seen_at at most once per minute to limit writes.
// maxGrantAge decides SessionUser.GrantsStale against the database clock.
func lookupSession(ctx context.Context, q store.DBTX, idHash []byte, maxGrantAge time.Duration) (*SessionUser, error) {
	row, err := queries.LookupSession(ctx, q, identitydb.LookupSessionParams{IDHash: idHash, MaxGrantAgeSecs: maxGrantAge.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	return &SessionUser{UserID: row.ID, GitHubID: row.GithubID, Login: row.Login, Name: row.Name, AvatarURL: row.AvatarUrl, GrantsStale: row.GrantsStale}, err
}

// deleteSession removes one session resolved only by its opaque cookie hash.
func deleteSession(ctx context.Context, q store.DBTX, idHash []byte) error {
	return queries.DeleteSession(ctx, q, idHash)
}

// deleteUserSession retires one session only when it belongs to userID.
func deleteUserSession(ctx context.Context, q store.DBTX, idHash []byte, userID int64) error {
	return queries.DeleteUserSession(ctx, q, identitydb.DeleteUserSessionParams{IDHash: idHash, UserID: userID})
}

// MarkGrantsVerified records that GitHub just confirmed the grants for this session.
func MarkGrantsVerified(ctx context.Context, q store.DBTX, idHash []byte) error {
	n, err := queries.MarkGrantsVerified(ctx, q, idHash)
	if err == nil && n == 0 {
		return store.ErrNotFound
	}
	return err
}
