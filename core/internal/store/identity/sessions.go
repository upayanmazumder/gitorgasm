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
	// GrantsStale reports that GitHub has not confirmed this session's installation grants
	// through its own token within the maximum age passed to LookupSession.
	GrantsStale bool `json:"-"`
	// GrantsGeneration counts grant publications and expiries of this session. A verification
	// publishes only if no other one has changed the session's grants since it started.
	GrantsGeneration int64 `json:"-"`
}

// Principal names this session and its user for a user-bound database transaction.
func (u *SessionUser) Principal() store.Principal {
	return store.Principal{UserID: u.UserID, SessionHash: u.SessionHash}
}

// lookupSession updates last_seen_at at most once per minute to limit writes.
// maxGrantAge decides SessionUser.GrantsStale against the database clock.
func lookupSession(ctx context.Context, q store.DBTX, idHash []byte, maxGrantAge time.Duration) (*SessionUser, error) {
	row, err := queries.LookupSession(ctx, q, identitydb.LookupSessionParams{IDHash: idHash, MaxGrantAgeSecs: maxGrantAge.Seconds()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, store.ErrNotFound
	}
	return &SessionUser{UserID: row.ID, GitHubID: row.GithubID, Login: row.Login, Name: row.Name, AvatarURL: row.AvatarUrl,
		GrantsStale: row.GrantsStale, GrantsGeneration: row.GrantsGeneration}, err
}

// deleteSession removes one session resolved only by its opaque cookie hash.
func deleteSession(ctx context.Context, q store.DBTX, idHash []byte) error {
	return queries.DeleteSession(ctx, q, idHash)
}

// ErrSessionGone reports that the session ended before its verified grants could be published.
var ErrSessionGone = errors.New("session ended before grant publication")

// ErrGrantsSuperseded reports that another verification or an expiry changed the session's
// grants after this verification started, so its older result is not published.
var ErrGrantsSuperseded = errors.New("session grants changed during verification")

// ErrAuthorizationRevoked reports that GitHub revoked the user's authorization after the grants
// were read, so the read is not published.
var ErrAuthorizationRevoked = errors.New("authorization revoked after the grants were read")

// lockSessionGrants locks one live session and checks that no other verification or expiry
// changed its grants since expected was read.
func lockSessionGrants(ctx context.Context, q store.DBTX, p store.Principal, expected int64) error {
	generation, err := queries.LockSessionGrants(ctx, q, identitydb.LockSessionGrantsParams{IDHash: p.SessionHash, UserID: p.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSessionGone
	}
	if err != nil {
		return err
	}
	if generation != expected {
		return ErrGrantsSuperseded
	}
	return nil
}

// checkRevocation refuses grants read at readAt when a revocation at or after that time exists.
func checkRevocation(revokedAt *time.Time, readAt time.Time) error {
	if revokedAt != nil && !readAt.After(*revokedAt) {
		return ErrAuthorizationRevoked
	}
	return nil
}

// publishSessionGrants replaces the grants of one session and marks them verified at readAt.
func publishSessionGrants(ctx context.Context, q store.DBTX, userID int64, idHash []byte, installationIDs []int64, readAt time.Time) error {
	if err := queries.ReplaceSessionInstallations(ctx, q, identitydb.ReplaceSessionInstallationsParams{
		IDHash: idHash, UserID: userID, InstallationIds: installationIDs,
	}); err != nil {
		return err
	}
	n, err := queries.MarkGrantsVerified(ctx, q, identitydb.MarkGrantsVerifiedParams{IDHash: idHash, UserID: userID, ReadAt: readAt})
	if err == nil && n == 0 {
		return ErrSessionGone
	}
	return err
}

// deleteUserSession retires one session only when it belongs to userID.
func deleteUserSession(ctx context.Context, q store.DBTX, idHash []byte, userID int64) error {
	return queries.DeleteUserSession(ctx, q, identitydb.DeleteUserSessionParams{IDHash: idHash, UserID: userID})
}

// SessionAwaitsOwnGrants reports whether a live session still has to verify its grants with
// GitHub, as a session signed in before per-session grants did until its next request.
func SessionAwaitsOwnGrants(ctx context.Context, q store.DBTX, userID int64, sessionHash []byte) (bool, error) {
	return queries.SessionAwaitsOwnGrants(ctx, q, identitydb.SessionAwaitsOwnGrantsParams{IDHash: sessionHash, UserID: userID})
}
