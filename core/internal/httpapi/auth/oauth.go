package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/requestid"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

// Login starts browser-bound sign-in with PKCE. GitHub setup parameters are still ignored;
// only a validated same-origin return_to path is read.
func (s *Handler) Login(w http.ResponseWriter, r *http.Request) {
	state, verifier := secure.RandomToken(), secure.RandomToken()
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	returnTo := r.URL.Query().Get("return_to")
	if _, ok := validReturnPath(returnTo); !ok {
		returnTo = ""
	}
	s.setCookie(w, oauthCookie, state+"."+verifier+"."+base64.RawURLEncoding.EncodeToString([]byte(returnTo)), 10*time.Minute)
	http.Redirect(w, r, s.GitHub.AuthorizeURL(state, challenge), http.StatusFound)
}

func (s *Handler) Install(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, s.GitHub.InstallURL(), http.StatusFound)
}

// Callback stores identity, installation grants, and a session before queuing syncs.
func (s *Handler) Callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := r.Cookie(s.cookieName(oauthCookie))
	s.clearCookie(w, oauthCookie)
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "oauth_state_missing", "login session expired; start again")
		return
	}
	parts := strings.SplitN(c.Value, ".", 3)
	var state, verifier, returnTo string
	ok := len(parts) >= 2
	if ok {
		state, verifier = parts[0], parts[1]
	}
	if len(parts) == 3 {
		if b, err := base64.RawURLEncoding.DecodeString(parts[2]); err == nil {
			returnTo = string(b)
		}
	}
	got := r.URL.Query().Get("state")
	if !ok || state == "" || verifier == "" || got == "" || subtle.ConstantTimeCompare([]byte(state), []byte(got)) != 1 {
		response.Error(w, r, http.StatusBadRequest, "oauth_state_mismatch", "login state mismatch")
		return
	}
	code := r.URL.Query().Get("code")
	if r.URL.Query().Get("error") != "" || code == "" {
		response.Error(w, r, http.StatusBadRequest, "oauth_denied", "GitHub did not return an authorization code")
		return
	}

	// The database time before GitHub is asked; a revocation received after it is newer than this sign-in.
	readAt, err := s.Identity.Now(ctx)
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	tok, err := s.GitHub.ExchangeCode(ctx, code, verifier)
	if err != nil {
		s.githubError(w, r, err)
		return
	}
	user, err := s.GitHub.GetAuthenticatedUser(ctx, tok.AccessToken)
	if err != nil {
		s.githubError(w, r, err)
		return
	}
	// GET /user/installations also lists repository collaborators; keep verified members and owners only.
	insts, err := s.verifiedInstallations(ctx, tok.AccessToken, user.ID)
	if err != nil {
		s.githubError(w, r, err)
		return
	}

	// The session this browser already holds is retired with the new one's creation.
	var previousHash []byte
	if c, err := r.Cookie(s.cookieName(sessionCookie)); err == nil && c.Value != "" {
		previousHash = secure.Hash(c.Value)
	}
	sessionID := secure.RandomToken()
	err = s.Identity.PublishOAuth(ctx, user, insts, readAt, previousHash, requestid.From(ctx), s.Jobs, func(userID int64) identity.NewSession {
		return s.sealSession(sessionID, userID, tok)
	})
	if errors.Is(err, identity.ErrAuthorizationRevoked) {
		response.Error(w, r, http.StatusBadRequest, "github_auth_failed", "GitHub rejected the authorization; start again")
		return
	}
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	s.setCookie(w, sessionCookie, sessionID, s.Cfg.SessionTTL)
	dest := s.Cfg.AppOrigin.JoinPath("organizations")
	if p, ok := validReturnPath(returnTo); ok {
		dest = s.Cfg.AppOrigin.ResolveReference(&url.URL{Path: p.Path, RawQuery: p.RawQuery})
	}
	http.Redirect(w, r, dest.String(), http.StatusFound)
}
