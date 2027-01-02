package auth

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/upayanmazumder/gitorgasm/core/internal/authn"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

// sealSession binds sealed tokens to their user id so copied ciphertext cannot decrypt.
func (s *Handler) sealSession(sessionID string, userID int64, tok *models.UserToken) identity.NewSession {
	ad := []byte(strconv.FormatInt(userID, 10))
	ns := identity.NewSession{
		IDHash:      secure.Hash(sessionID),
		UserID:      userID,
		KeyVersion:  s.Keyring.Version(),
		TokenSealed: s.Keyring.Seal([]byte(tok.AccessToken), ad),
		ExpiresAt:   s.Now().Add(s.Cfg.SessionTTL),
	}
	if tok.RefreshToken != "" {
		ns.RefreshSealed = s.Keyring.Seal([]byte(tok.RefreshToken), ad)
	}
	if !tok.ExpiresAt.IsZero() {
		ns.TokenExpiresAt = &tok.ExpiresAt
	}
	if !tok.RefreshExpiresAt.IsZero() {
		ns.RefreshExpiresAt = &tok.RefreshExpiresAt
	}
	now := s.Now()
	ns.TokenRefreshedAt = &now
	return ns
}

func (s *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(s.cookieName(sessionCookie)); err == nil {
		if err := s.Identity.DeleteSession(r.Context(), secure.Hash(c.Value)); err != nil {
			response.InternalError(s.Log, w, r, err)
			return
		}
	}
	s.clearCookie(w, sessionCookie)
	s.clearCookie(w, oauthCookie)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Handler) RequireSession(next func(http.ResponseWriter, *http.Request, *identity.SessionUser)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(s.cookieName(sessionCookie))
		if err != nil || c.Value == "" {
			response.Error(w, r, http.StatusUnauthorized, "unauthenticated", "sign in required")
			return
		}
		sessionHash := secure.Hash(c.Value)
		u, err := s.Identity.LookupSession(r.Context(), sessionHash, GrantMaxAge)
		if errors.Is(err, store.ErrNotFound) {
			s.sessionEnded(w, r)
			return
		}
		if err != nil {
			response.InternalError(s.Log, w, r, err)
			return
		}
		u.SessionHash = sessionHash
		login := r.PathValue("login")
		var orgID int64
		if !u.GrantsStale && login != "" {
			id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
			if !ok {
				return
			}
			orgID = id
		}
		// Without GitHub stale grants can never be confirmed, whatever state the token is in.
		if u.GrantsStale && s.GitHub == nil {
			response.Error(w, r, http.StatusServiceUnavailable, "github_not_configured", "The GitHub App is not configured on this deployment.")
			return
		}
		if _, err := s.tokenManager().Valid(r.Context(), u.UserID, sessionHash); err != nil {
			s.tokenFailure(w, r, err)
			return
		}
		if u.GrantsStale && !s.reverifyGrants(w, r, u) {
			return
		}
		// Stale grants must be replaced before resolving a newly restored membership.
		if u.GrantsStale && login != "" {
			id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
			if !ok {
				return
			}
			orgID = id
		}
		if login != "" {
			r = r.WithContext(access.WithResolvedOrganization(r.Context(), login, orgID))
		}
		next(w, r, u)
	}
}

// sessionEnded clears the cookie of a session that no longer exists.
func (s *Handler) sessionEnded(w http.ResponseWriter, r *http.Request) {
	s.clearCookie(w, sessionCookie)
	response.Error(w, r, http.StatusUnauthorized, "unauthenticated", "session expired")
}

func (s *Handler) Me(w http.ResponseWriter, _ *http.Request, u *identity.SessionUser) {
	response.JSON(w, http.StatusOK, u)
}

func (s *Handler) tokenManager() *authn.Manager {
	return &authn.Manager{Pool: s.Pool, GitHub: s.GitHub, Keyring: s.Keyring, Skew: s.Cfg.TokenRefreshSkew, Now: s.Now}
}

func (s *Handler) tokenFailure(w http.ResponseWriter, r *http.Request, err error) {
	if failure, ok := errors.AsType[*authn.TokenError](err); ok {
		if failure.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(failure.RetryAfter.Seconds()))))
		}
		response.Error(w, r, failure.Status, failure.Code, failure.Message)
		return
	}
	response.Error(w, r, http.StatusServiceUnavailable, "github_unavailable", "GitHub credentials could not be refreshed; retry later.")
}
