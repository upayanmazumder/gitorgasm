package authn

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

// TokenError is safe to return to clients and contains no credential or upstream text.
type TokenError struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *TokenError) Error() string { return e.Message }

func reauthenticationRequired() error {
	return &TokenError{Status: http.StatusUnauthorized, Code: "github_reauthentication_required", Message: "Sign in again to reconnect your GitHub account."}
}

func unavailable() error {
	return &TokenError{Status: http.StatusServiceUnavailable, Code: "github_unavailable", Message: "GitHub credentials could not be refreshed; retry later.", RetryAfter: time.Second}
}

// Manager shares exact-session refresh serialization between API and worker processes.
type Manager struct {
	Pool    *pgxpool.Pool
	GitHub  *github.Client
	Keyring *secure.Keyring
	Skew    time.Duration
	Now     func() time.Time
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

func (m *Manager) needsRefresh(c *identity.SessionCredential) bool {
	skew := m.Skew
	if skew <= 0 {
		skew = 5 * time.Minute
	}
	return c.TokenExpiresAt != nil && !c.TokenExpiresAt.After(m.now().Add(skew))
}

func (m *Manager) open(c *identity.SessionCredential, sealed []byte) (string, error) {
	plain, err := m.Keyring.Open(c.KeyVersion, sealed, []byte(strconv.FormatInt(c.UserID, 10)))
	if err != nil || len(plain) == 0 {
		return "", reauthenticationRequired()
	}
	token := string(plain)
	clear(plain)
	return token, nil
}

// Valid never substitutes a different session belonging to the same user.
func (m *Manager) Valid(ctx context.Context, userID int64, sessionHash []byte) (string, error) {
	if m.Pool == nil || m.Keyring == nil {
		return "", unavailable()
	}
	credential, err := m.lookup(ctx, userID, sessionHash)
	if err != nil {
		return "", credentialError(err)
	}
	if !m.needsRefresh(credential) {
		return m.open(credential, credential.TokenSealed)
	}

	// Once refresh starts, finish persisting its single-use result even if the request disconnects.
	refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var token string
	var resultErr error
	err = store.WithUser(refreshCtx, m.Pool, store.Principal{UserID: userID, SessionHash: sessionHash}, func(tx pgx.Tx) error {
		current, err := identity.LockSessionCredential(refreshCtx, tx, userID, sessionHash, m.now())
		if err != nil {
			return err
		}
		if !current.SessionExpiresAt.After(m.now()) {
			return store.ErrNotFound
		}
		if !m.needsRefresh(current) {
			token, resultErr = m.open(current, current.TokenSealed)
			return nil
		}
		if len(current.RefreshSealed) == 0 || current.RefreshExpiresAt == nil || !current.RefreshExpiresAt.After(m.now()) {
			resultErr = reauthenticationRequired()
			return nil
		}
		refreshToken, err := m.open(current, current.RefreshSealed)
		if err != nil {
			resultErr = err
			return nil //nolint:nilerr // The failure is reported through resultErr after the transaction commits.
		}
		if m.GitHub == nil {
			resultErr = &TokenError{Status: http.StatusServiceUnavailable, Code: "github_not_configured", Message: "The GitHub App is not configured on this deployment."}
			return nil
		}
		callCtx, stop := context.WithTimeout(refreshCtx, 5*time.Second)
		rotated, err := m.GitHub.RefreshUserToken(callCtx, refreshToken)
		stop()
		if err != nil {
			if api, ok := errors.AsType[*github.APIError](err); ok {
				if api.OAuthCode == "bad_refresh_token" && api.Kind == github.KindUnauthorized {
					resultErr = reauthenticationRequired()
					return nil
				}
				// A successful HTTP response without decodable credentials may have consumed the refresh.
				if api.Status >= 200 && api.Status < 300 && api.OAuthCode == "" {
					if err := identity.InvalidateSessionTokens(refreshCtx, tx, userID, sessionHash, m.now()); err != nil {
						return err
					}
				}
				if api.Kind == github.KindRateLimited {
					resultErr = &TokenError{Status: http.StatusServiceUnavailable, Code: "github_rate_limited", Message: "GitHub rate limit reached; retry later.", RetryAfter: api.RetryAfter}
					return nil
				}
			}
			resultErr = unavailable()
			return nil
		}
		incomplete := rotated.AccessToken == "" || rotated.ExpiresIn < 0
		if rotated.ExpiresIn > 0 {
			incomplete = incomplete || rotated.ExpiresAt.IsZero() || rotated.RefreshToken == "" || rotated.RefreshExpiresAt.IsZero()
		}
		if incomplete {
			if err := identity.InvalidateSessionTokens(refreshCtx, tx, userID, sessionHash, m.now()); err != nil {
				return err
			}
			resultErr = unavailable()
			return nil
		}
		ad := []byte(strconv.FormatInt(userID, 10))
		now := m.now()
		replacement := identity.SessionCredential{
			KeyVersion:       m.Keyring.Version(),
			TokenSealed:      m.Keyring.Seal([]byte(rotated.AccessToken), ad),
			TokenRefreshedAt: &now,
		}
		if rotated.ExpiresIn > 0 {
			replacement.TokenExpiresAt = &rotated.ExpiresAt
			replacement.RefreshSealed = m.Keyring.Seal([]byte(rotated.RefreshToken), ad)
			replacement.RefreshExpiresAt = &rotated.RefreshExpiresAt
		}
		if err := identity.ReplaceSessionTokens(refreshCtx, tx, userID, sessionHash, replacement); err != nil {
			return err
		}
		if !current.SessionExpiresAt.After(m.now()) {
			resultErr = credentialError(store.ErrNotFound)
			return nil
		}
		token = rotated.AccessToken
		return nil
	})
	if err != nil {
		var postgres *pgconn.PgError
		if errors.As(err, &postgres) && postgres.Code == "55P03" {
			// The other process may have won; do not revoke or attempt a second refresh.
			current, readErr := m.lookup(ctx, userID, sessionHash)
			if readErr != nil {
				return "", credentialError(readErr)
			}
			if !m.needsRefresh(current) {
				return m.open(current, current.TokenSealed)
			}
			return "", unavailable()
		}
		return "", credentialError(err)
	}
	return token, resultErr
}

func (m *Manager) lookup(ctx context.Context, userID int64, sessionHash []byte) (*identity.SessionCredential, error) {
	var credential *identity.SessionCredential
	err := store.WithUser(ctx, m.Pool, store.Principal{UserID: userID, SessionHash: sessionHash}, func(tx pgx.Tx) error {
		var err error
		credential, err = identity.LookupSessionCredential(ctx, tx, userID, sessionHash, m.now())
		return err
	})
	return credential, err
}

func credentialError(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return &TokenError{Status: http.StatusUnauthorized, Code: "session_expired", Message: "Your session has expired. Sign in again."}
	}
	return unavailable()
}
