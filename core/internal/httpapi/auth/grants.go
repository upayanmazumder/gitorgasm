package auth

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

// GrantMaxAge bounds how long a session keeps installation grants without GitHub confirming them.
// A user removed from an organization loses access on the first request after this age.
const GrantMaxAge = 15 * time.Minute

// verifiedInstallations keeps only installations whose data the user may read as a whole.
// GET /user/installations also lists installations where the user is merely a collaborator on
// one repository, so each entry needs proof of membership or ownership.
func (s *Handler) verifiedInstallations(ctx context.Context, token string, githubUserID int64) ([]models.Installation, error) {
	listed, err := s.GitHub.ListUserInstallations(ctx, token)
	if err != nil {
		return nil, err
	}
	kept := make([]models.Installation, 0, len(listed))
	for i := range listed {
		ok, err := s.mayReadInstallation(ctx, token, githubUserID, &listed[i])
		if err != nil {
			return nil, err
		}
		if ok {
			kept = append(kept, listed[i])
		}
	}
	return kept, nil
}

func (s *Handler) mayReadInstallation(ctx context.Context, token string, githubUserID int64, inst *models.Installation) (bool, error) {
	if inst.Account == nil {
		return false, nil
	}
	switch inst.Account.Kind() {
	case "User":
		return inst.Account.ID == githubUserID, nil
	case "Organization":
		// orgs/get-membership-for-authenticated-user: 404 means not affiliated; 403 means the
		// organization blocks the app. Neither grants access.
		m, err := s.GitHub.OrganizationMembership(ctx, token, inst.Account.Name())
		if github.IsKind(err, github.KindNotFound) || github.IsKind(err, github.KindForbidden) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return m.State == "active" && (m.Role == "admin" || m.Role == "member") &&
			m.Organization != nil && m.Organization.ID == inst.Account.ID &&
			(m.User == nil || m.User.ID == githubUserID), nil
	default:
		return false, nil
	}
}

// reverifyGrants replaces the user's grants from GitHub using this session's own token.
// It writes the response itself and returns false when the request must not continue.
func (s *Handler) reverifyGrants(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) bool {
	ctx := r.Context()
	reauthenticate := func() bool {
		response.Error(w, r, http.StatusUnauthorized, "github_reauthentication_required", "Sign in again to reconnect your GitHub account.")
		return false
	}
	token, err := s.tokenManager().Valid(ctx, u.UserID, u.SessionHash)
	if err != nil {
		s.tokenFailure(w, r, err)
		return false
	}

	insts, err := s.verifiedInstallations(ctx, token, u.GitHubID)
	if github.IsKind(err, github.KindUnauthorized) {
		// Another process may have rotated the token during this GitHub read.
		current, tokenErr := s.tokenManager().Valid(ctx, u.UserID, u.SessionHash)
		if tokenErr != nil {
			s.tokenFailure(w, r, tokenErr)
			return false
		}
		if current != token {
			insts, err = s.verifiedInstallations(ctx, current, u.GitHubID)
		}
		if github.IsKind(err, github.KindUnauthorized) {
			return reauthenticate()
		}
	}
	if err != nil {
		// Fail closed: a user must not keep access by making GitHub verification fail.
		s.refreshFailure(w, r, err)
		return false
	}
	err = s.Identity.RefreshGrants(ctx, u.UserID, u.SessionHash, insts)
	if errors.Is(err, store.ErrNotFound) {
		// The session ended during the GitHub read, for example by a revoked authorization.
		s.clearCookie(w, sessionCookie)
		response.Error(w, r, http.StatusUnauthorized, "unauthenticated", "session expired")
		return false
	}
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return false
	}
	return true
}

// refreshFailure maps a failed re-verification to a retryable error without upstream detail.
func (s *Handler) refreshFailure(w http.ResponseWriter, r *http.Request, err error) {
	if apiErr, ok := errors.AsType[*github.APIError](err); ok {
		s.Log.WarnContext(r.Context(), "grant re-verification failed", "operation", apiErr.Operation, "status", apiErr.Status, "kind", int(apiErr.Kind))
		if apiErr.Kind == github.KindRateLimited {
			seconds := max(1, int((apiErr.RetryAfter+time.Second-1)/time.Second))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			response.Error(w, r, http.StatusServiceUnavailable, "github_rate_limited", "GitHub rate limit reached; retry later")
			return
		}
	} else {
		s.Log.ErrorContext(r.Context(), "grant re-verification failed", "error", err)
	}
	response.Error(w, r, http.StatusServiceUnavailable, "github_unavailable", "GitHub could not confirm your access; retry later")
}
