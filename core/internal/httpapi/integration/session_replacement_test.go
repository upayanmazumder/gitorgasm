package integration_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestSigningInAgainRetiresOnlyThatBrowsersSession(t *testing.T) {
	var failExchange atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/login/oauth/access_token":
			if failExchange.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"fixture-user-token","token_type":"bearer"}`))
		case "/user":
			_, _ = w.Write([]byte(`{"id":1,"login":"alice"}`))
		case "/user/installations":
			_, _ = w.Write([]byte(`{"installations":[]}`))
		default:
			t.Errorf("unexpected GitHub call %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()
	h := newHarnessWithGitHub(t, &config.GitHub{
		APIBaseURL: upstream.URL, WebBaseURL: upstream.URL,
		OAuthCallback: appOrigin + "/api/v1/auth/callback", RequestTimeout: time.Second,
	})
	browser := h.seedTenant(1, "acme", 100, 10)
	otherDevice := h.seedTenant(1, "acme", 100, 10)
	otherUser := h.seedTenant(2, "org", 200, 20)
	me := func(session string) int { return h.do("GET", "/v1/me", session, nil, nil).Code }

	// A failed sign-in keeps the browser's current session.
	failExchange.Store(true)
	cookie, state, _ := startOAuth(t, h, browser)
	if rec := completeOAuth(t, h, cookie, state, browser); rec.Code == http.StatusFound {
		t.Fatalf("failed sign-in = %d", rec.Code)
	}
	if got := me(browser); got != http.StatusOK {
		t.Fatalf("session after failed sign-in = %d, want 200", got)
	}
	failExchange.Store(false)

	cookie, state, _ = startOAuth(t, h, browser)
	rec := completeOAuth(t, h, cookie, state, browser)
	if rec.Code != http.StatusFound {
		t.Fatalf("sign-in = %d %s", rec.Code, rec.Body)
	}
	fresh := responseCookie(t, rec, "__Host-gitorgasm_session").Value
	if got := me(browser); got != http.StatusUnauthorized {
		t.Fatalf("previous session = %d, want 401", got)
	}
	for name, session := range map[string]string{"new": fresh, "other device": otherDevice} {
		if got := me(session); got != http.StatusOK {
			t.Fatalf("%s session = %d, want 200", name, got)
		}
	}

	// A session of a different user presented by the browser is left to that user.
	cookie, state, _ = startOAuth(t, h, otherUser)
	if rec := completeOAuth(t, h, cookie, state, otherUser); rec.Code != http.StatusFound {
		t.Fatalf("sign-in over another user's session = %d %s", rec.Code, rec.Body)
	}
	if got := me(otherUser); got != http.StatusOK {
		t.Fatalf("other user's session = %d, want 200", got)
	}
}
