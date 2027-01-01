package authn_test

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

// truncatedResponse sends the status and the start of a longer body, then drops the connection.
func truncatedResponse(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "4096")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body[:len(body)/2]))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		panic(http.ErrAbortHandler)
	}
}

func TestTruncatedSuccessfulRefreshCannotReplayConsumedToken(t *testing.T) {
	f := newTokenFixture(t, truncatedResponse(http.StatusOK, rotatedResponse))
	_, err := f.manager.Valid(t.Context(), f.userID, f.hash)
	assertTokenError(t, err, 503, "github_unavailable")
	_, err = f.manager.Valid(t.Context(), f.userID, f.hash)
	assertTokenError(t, err, 401, "github_reauthentication_required")
	if f.calls.Load() != 1 {
		t.Fatalf("refresh endpoint called %d times, want the consumed refresh never sent again", f.calls.Load())
	}
}

func TestTruncatedFailedRefreshPreservesCredentials(t *testing.T) {
	f := newTokenFixture(t, truncatedResponse(http.StatusServiceUnavailable, `{"message":"service unavailable, try again"}`))
	before, err := identity.LookupSessionCredential(t.Context(), f.pool, f.userID, f.hash, f.now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.manager.Valid(t.Context(), f.userID, f.hash)
	assertTokenError(t, err, 503, "github_unavailable")
	after, err := identity.LookupSessionCredential(t.Context(), f.pool, f.userID, f.hash, f.now)
	if err != nil || !bytes.Equal(before.TokenSealed, after.TokenSealed) || !bytes.Equal(before.RefreshSealed, after.RefreshSealed) {
		t.Fatal("a failed refresh with a truncated body destroyed the session credentials")
	}
}
