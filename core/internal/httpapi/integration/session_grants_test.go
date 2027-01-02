package integration_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
)

// sessionGitHub answers each user token with its own installation list, as GitHub does when
// each sign-in carries its own organization authorizations.
type sessionGitHub struct {
	mu       sync.Mutex
	installs map[string]string // bearer token -> JSON array of installations
	calls    int
	// hold, when set, blocks GET /user/installations after entered is closed until release closes.
	hold             bool
	entered, release chan struct{}
}

func (f *sessionGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	installs, ok := f.installs[token]
	hold := f.hold && r.URL.Path == "/user/installations"
	if r.URL.Path == "/user/installations" {
		f.calls++
	}
	f.mu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if hold {
		close(f.entered)
		<-f.release
	}
	switch r.URL.Path {
	case "/user/installations":
		_, _ = w.Write([]byte(`{"total_count":0,"installations":` + installs + `}`))
	case "/user/memberships/orgs/acme":
		_, _ = w.Write([]byte(membershipJSON("acme", 100, "active", "member")))
	case "/user/memberships/orgs/globex":
		_, _ = w.Write([]byte(membershipJSON("globex", 200, "active", "member")))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *sessionGitHub) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

const (
	narrowInstalls = `[` + `{"id":10,"repository_selection":"all","account":{"id":100,"login":"acme","type":"Organization"}}` + `]`
	wideInstalls   = `[` + `{"id":10,"repository_selection":"all","account":{"id":100,"login":"acme","type":"Organization"}},` +
		`{"id":20,"repository_selection":"all","account":{"id":200,"login":"globex","type":"Organization"}}` + `]`
)

// newSessionGrantHarness seeds user 1 with acme and globex and returns two sessions of that user
// whose tokens GitHub answers with acme only and with both organizations.
func newSessionGrantHarness(t *testing.T) (*harness, *sessionGitHub, string, string) {
	t.Helper()
	gh := &sessionGitHub{installs: map[string]string{"narrow-token": narrowInstalls, "wide-token": wideInstalls}}
	upstream := httptest.NewServer(gh)
	t.Cleanup(upstream.Close)
	h := newHarnessWithGitHub(t, &config.GitHub{
		APIBaseURL: upstream.URL, WebBaseURL: upstream.URL, InstallURL: upstream.URL + "/install",
		OAuthCallback: appOrigin + "/api/v1/auth/callback", RequestTimeout: 5 * time.Second,
	})
	h.seedTenant(1, "globex", 200, 20, "roadmap")
	narrow := h.seedTenant(1, "acme", 100, 10, "tool")
	h.sealSessionToken(narrow, "narrow-token", nil)
	wide := h.addSession(h.userID(1), "wide-token")
	h.sealSessionToken(wide, "wide-token", nil)
	// Neither session has published grants of its own yet: both verify on their next request.
	h.exec(`DELETE FROM session_installations`)
	h.exec(`UPDATE sessions SET session_grants_verified_at = NULL`)
	return h, gh, narrow, wide
}

func orgLogins(t *testing.T, h *harness, session string) []string {
	t.Helper()
	rec := h.do("GET", "/v1/organizations", session, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("organizations = %d %s", rec.Code, rec.Body)
	}
	var logins []string
	for _, org := range decode[page](t, rec).Data {
		logins = append(logins, org.Login)
	}
	return logins
}

func TestSessionsOfOneUserSeeOnlyTheirOwnVerifiedInstallations(t *testing.T) {
	for _, order := range []string{"narrow first", "wide first"} {
		t.Run(order, func(t *testing.T) {
			h, _, narrow, wide := newSessionGrantHarness(t)
			first, second := narrow, wide
			if order == "wide first" {
				first, second = wide, narrow
			}
			orgLogins(t, h, first)
			orgLogins(t, h, second)
			check := func(stage string) {
				t.Helper()
				if got := strings.Join(orgLogins(t, h, narrow), ","); got != "acme" {
					t.Fatalf("%s: narrow session organizations = %s, want acme", stage, got)
				}
				if got := strings.Join(orgLogins(t, h, wide), ","); got != "acme,globex" {
					t.Fatalf("%s: wide session organizations = %s, want acme,globex", stage, got)
				}
				for _, path := range []string{"/repositories", "/scores", "/sync", "/scores/presets", "/analytics/overview"} {
					if rec := h.do("GET", "/v1/organizations/globex"+path, narrow, nil, nil); rec.Code != http.StatusNotFound {
						t.Fatalf("%s: narrow session globex%s = %d, want 404", stage, path, rec.Code)
					}
				}
				if rec := h.do("GET", "/v1/organizations/globex/repositories", wide, nil, nil); rec.Code != http.StatusOK {
					t.Fatalf("%s: wide session globex repositories = %d, want 200", stage, rec.Code)
				}
			}
			check("after both verified")
			// Either session re-verifying leaves the other session's grants as they were.
			for _, session := range []string{first, second} {
				h.ageGrants(session)
				orgLogins(t, h, session)
				check("after a re-verification")
			}
		})
	}
}

func TestExistingSessionWithoutOwnGrantsReverifiesOnNextRequest(t *testing.T) {
	h, gh, narrow, _ := newSessionGrantHarness(t)
	// The user-wide set still lists globex, as a broader sign-in on another device wrote it.
	h.exec(`INSERT INTO user_installations (user_id, installation_id) VALUES ($1, 10), ($1, 20) ON CONFLICT DO NOTHING`, h.userID(1))
	rec := h.do("GET", "/v1/organizations/acme/repositories", narrow, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("first request after rollout = %d %s, want 200", rec.Code, rec.Body)
	}
	gh.set(func() {
		if gh.calls != 1 {
			t.Fatalf("GitHub calls = %d, want one re-verification", gh.calls)
		}
	})
	if rec := h.do("GET", "/v1/organizations/globex/repositories", narrow, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("user-wide grant reached a session that did not verify it: %d", rec.Code)
	}
}

func TestRemovedSessionDoesNotPublishAnInFlightGrantRefresh(t *testing.T) {
	h, gh, narrow, wide := newSessionGrantHarness(t)
	orgLogins(t, h, wide)
	gh.set(func() { gh.hold, gh.entered, gh.release = true, make(chan struct{}), make(chan struct{}) })
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- h.do("GET", "/v1/organizations/acme/repositories", narrow, nil, nil) }()
	<-gh.entered
	// GitHub confirmed the grants; sign-out commits before the refresh publishes them.
	logout := h.do("POST", "/v1/auth/logout", narrow, nil, map[string]string{"Origin": appOrigin})
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout = %d %s", logout.Code, logout.Body)
	}
	close(gh.release)
	if rec := <-done; rec.Code != http.StatusUnauthorized {
		t.Fatalf("in-flight refresh after sign-out = %d %s, want 401", rec.Code, rec.Body)
	}
	var sessions, grants int
	if err := h.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM sessions WHERE id_hash = $1),
		(SELECT count(*) FROM session_installations WHERE session_id_hash = $1)`, secure.Hash(narrow)).Scan(&sessions, &grants); err != nil {
		t.Fatal(err)
	}
	if sessions != 0 || grants != 0 {
		t.Fatalf("removed session rows = %d, grants = %d, want none", sessions, grants)
	}
	if got := strings.Join(orgLogins(t, h, wide), ","); got != "acme,globex" {
		t.Fatalf("other session lost its grants: %s", got)
	}
}

func TestSignOutRemovesOnlyThatSessionsGrants(t *testing.T) {
	h, _, narrow, wide := newSessionGrantHarness(t)
	orgLogins(t, h, narrow)
	orgLogins(t, h, wide)
	if rec := h.do("POST", "/v1/auth/logout", wide, nil, map[string]string{"Origin": appOrigin}); rec.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rec.Code)
	}
	var wideGrants, narrowGrants int
	if err := h.pool.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM session_installations WHERE session_id_hash = $1),
		(SELECT count(*) FROM session_installations WHERE session_id_hash = $2)`, secure.Hash(wide), secure.Hash(narrow)).Scan(&wideGrants, &narrowGrants); err != nil {
		t.Fatal(err)
	}
	if wideGrants != 0 || narrowGrants != 1 {
		t.Fatalf("grants after sign-out: signed out %d, other %d", wideGrants, narrowGrants)
	}
	if rec := h.do("GET", "/v1/organizations/globex/repositories", wide, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out session = %d, want 401", rec.Code)
	}
}

func TestOrganizationNotificationsFollowTheSessionsOwnGrants(t *testing.T) {
	h, _, narrow, wide := newSessionGrantHarness(t)
	orgLogins(t, h, narrow)
	orgLogins(t, h, wide)
	h.exec(`INSERT INTO notifications (user_id, installation_id, category, title, body, url, dedupe_key)
		VALUES ($1, 20, 'org_weekly_digest', 'Last week in globex', '3 commits', '/organizations/globex', 'org')`, h.userID(1))
	if got := decode[notificationPage](t, h.do("GET", "/v1/notifications", wide, nil, nil)); len(got.Data) != 1 || got.UnreadCount != 1 {
		t.Fatalf("wide session notifications = %+v", got)
	}
	if got := decode[notificationPage](t, h.do("GET", "/v1/notifications", narrow, nil, nil)); len(got.Data) != 0 || got.UnreadCount != 0 {
		t.Fatalf("narrow session notifications = %+v", got)
	}
}

// A session that sees fewer organizations saves only what it sees: overrides that another
// session of the same user set for an organization outside its grants stay as they were.
func TestNarrowSessionPreferencesKeepOtherSessionsOverrides(t *testing.T) {
	h, _, narrow, wide := newSessionGrantHarness(t)
	orgLogins(t, h, narrow)
	orgLogins(t, h, wide)
	override := []byte(`{"defaults":[{"category":"product_update","push":true,"inbox":true}],
		"organizations":[{"login":"globex","overrides":[{"category":"org_scores_ready","push":false,"inbox":false}]}]}`)
	if rec := h.do("PUT", "/v1/notifications/preferences", wide, override, jsonHeaders()); rec.Code != http.StatusOK {
		t.Fatalf("wide save = %d %s", rec.Code, rec.Body)
	}
	defaults := []byte(`{"defaults":[{"category":"product_update","push":false,"inbox":true}],"organizations":[]}`)
	rec := h.do("PUT", "/v1/notifications/preferences", narrow, defaults, jsonHeaders())
	if got := decode[notificationPreferences](t, rec); rec.Code != http.StatusOK || len(got.Organizations) != 0 {
		t.Fatalf("narrow save = %d %s", rec.Code, rec.Body)
	}
	got := decode[notificationPreferences](t, h.do("GET", "/v1/notifications/preferences", wide, nil, nil))
	if len(got.Organizations) != 1 || got.Organizations[0].Login != "globex" || len(got.Organizations[0].Overrides) != 1 ||
		got.Organizations[0].Overrides[0].Category != "org_scores_ready" || got.Organizations[0].Overrides[0].Push {
		t.Fatalf("wide session preferences after the narrow save = %+v, want the globex override", got)
	}
	if got.Defaults[0].Category != "product_update" || got.Defaults[0].Push {
		t.Fatalf("wide session defaults = %+v, want the narrow session's product update default", got.Defaults)
	}
}
