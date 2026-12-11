package auth

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
)

// githubError maps upstream failures to stable API errors without leaking upstream bodies.
func (s *Handler) githubError(w http.ResponseWriter, r *http.Request, err error) {
	if apiErr, ok := errors.AsType[*github.APIError](err); ok {
		s.Log.WarnContext(r.Context(), "github call failed", "operation", apiErr.Operation, "status", apiErr.Status, "kind", int(apiErr.Kind))
		switch apiErr.Kind {
		case github.KindRateLimited:
			seconds := max(1, int((apiErr.RetryAfter+time.Second-1)/time.Second))
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			response.Error(w, r, http.StatusServiceUnavailable, "github_rate_limited", "GitHub rate limit reached; retry later")
			return
		case github.KindInvalid, github.KindUnauthorized:
			response.Error(w, r, http.StatusBadRequest, "github_auth_failed", "GitHub rejected the authorization; start again")
			return
		default: // Other failures report the generic upstream error below.
		}
	}
	s.Log.ErrorContext(r.Context(), "github call failed", "error", err)
	response.Error(w, r, http.StatusBadGateway, "github_unavailable", "GitHub request failed")
}
