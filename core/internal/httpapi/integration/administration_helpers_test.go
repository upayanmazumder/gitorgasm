package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	adminworker "github.com/upayanmazumder/gitorgasm/core/internal/jobs/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

const (
	adminInstallation = 10
	adminAccount      = 100
)

// adminGitHub serves the read endpoints that the administration API calls for organization acme.
type adminGitHub struct {
	t   *testing.T
	key *rsa.PrivateKey

	mu              sync.Mutex
	members         string            // installation Members permission
	suspended       bool              // installation suspension
	directoryStatus int               // nonzero forces a directory failure with private upstream text
	roles           map[string]string // user token -> organization role; "revoked" answers 401
	calls           []string          // "METHOD path" of every request
	tokens          []string          // Authorization values of user-authenticated requests
	searchAuth      []string          // Authorization values sent to the search endpoint
	queries         []string          // raw query strings of directory requests
	client          *github.Client
	writes          []string
	onWrite         func(string)
	writeStatus     int
	teamMissing     bool
}

func newAdminHarness(t *testing.T) (*harness, *adminGitHub) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &adminGitHub{t: t, key: key, members: "write", roles: map[string]string{}}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	cfg := &config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL, RequestTimeout: 5 * time.Second}
	f.client = github.New(cfg)
	h := newHarnessWithGitHub(t, cfg)
	return h, f
}

func (f *adminGitHub) set(fn func(*adminGitHub)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *adminGitHub) snapshot() (calls, tokens, searchAuth, queries []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...), append([]string(nil), f.tokens...), append([]string(nil), f.searchAuth...), append([]string(nil), f.queries...)
}

func (f *adminGitHub) handler() http.Handler {
	mux := http.NewServeMux()
	appAuth := func(r *http.Request) bool {
		raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		tok, err := jwt.ParseWithClaims(raw, &jwt.RegisteredClaims{}, func(*jwt.Token) (any, error) { return &f.key.PublicKey, nil },
			jwt.WithValidMethods([]string{"RS256"}))
		if err != nil {
			return false
		}
		iss, _ := tok.Claims.GetIssuer()
		return iss == "42"
	}
	user := func(r *http.Request) string {
		f.tokens = append(f.tokens, r.Header.Get("Authorization"))
		return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	writeJSON := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v) //nolint:errchkjson // A failed write only fails the test client.
	}
	next := func(w http.ResponseWriter, r *http.Request, page int) {
		q := r.URL.Query()
		q.Set("page", strconv.Itoa(page+1))
		w.Header().Set("Link", `<http://`+r.Host+r.URL.Path+`?`+q.Encode()+`>; rel="next"`)
	}
	page := func(r *http.Request) int {
		p, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || p < 1 {
			return 1
		}
		return p
	}
	mux.HandleFunc("GET /app/installations/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !appAuth(r) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id, accountID, login := adminInstallation, adminAccount, "acme"
		switch r.PathValue("id") {
		case strconv.Itoa(adminInstallation):
		case "20":
			id, accountID, login = 20, 200, "globex"
		default:
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
			return
		}
		var suspendedAt any
		if f.suspended {
			suspendedAt = "2026-10-01T00:00:00Z"
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id": id, "repository_selection": "all", "suspended_at": suspendedAt,
			"permissions": map[string]string{"metadata": "read", "members": f.members},
			"account":     map[string]any{"id": accountID, "login": login, "type": "Organization"},
		})
	})
	mux.HandleFunc("GET /user/memberships/orgs/{org}", func(w http.ResponseWriter, r *http.Request) {
		role, ok := f.roles[user(r)]
		if role == "revoked" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"message": "Bad credentials private-detail"})
			return
		}
		org := strings.ToLower(r.PathValue("org"))
		if !ok || (org != "acme" && org != "globex") {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
			return
		}
		accountID := adminAccount
		if org == "globex" {
			accountID = 200
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"state": "active", "role": role, "organization": map[string]any{"id": accountID, "login": org},
		})
	})
	mux.HandleFunc("GET /search/users", func(w http.ResponseWriter, r *http.Request) {
		f.searchAuth = append(f.searchAuth, r.Header.Get("Authorization"))
		f.queries = append(f.queries, r.URL.RawQuery)
		p := page(r)
		if p == 1 {
			next(w, r, p)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"total_count": 40, "incomplete_results": true,
			"items": []map[string]any{{"id": 1000 + p, "login": fmt.Sprintf("found%d", p), "type": "User", "email": "private@example.com"}},
		})
	})
	mux.HandleFunc("GET /orgs/{org}/members", func(w http.ResponseWriter, r *http.Request) {
		user(r)
		f.queries = append(f.queries, r.URL.RawQuery)
		p := page(r)
		if p < 3 {
			next(w, r, p)
		}
		writeJSON(w, http.StatusOK, []map[string]any{{"id": 2000 + p, "login": fmt.Sprintf("member%d", p), "type": "User", "site_admin": false}})
	})
	mux.HandleFunc("GET /orgs/{org}/teams", func(w http.ResponseWriter, r *http.Request) {
		user(r)
		f.queries = append(f.queries, r.URL.RawQuery)
		p := page(r)
		if p == 1 {
			next(w, r, p)
		}
		writeJSON(w, http.StatusOK, []map[string]any{{"id": 3000 + p, "name": fmt.Sprintf("Team %d", p), "slug": fmt.Sprintf("team-%d", p), "privacy": "secret", "description": "private"}})
	})
	mux.HandleFunc("GET /orgs/{org}/teams/{slug}", func(w http.ResponseWriter, r *http.Request) {
		user(r)
		if r.PathValue("slug") != "core" || f.teamMissing {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": 3000, "name": "Core", "slug": "core", "privacy": "closed", "description": "original"})
	})
	mux.HandleFunc("GET /users/{login}", func(w http.ResponseWriter, r *http.Request) {
		user(r)
		id := int64(20)
		if r.PathValue("login") == "renamed-alice" {
			id = 1
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "login": r.PathValue("login"), "type": "User"})
	})
	mux.HandleFunc("GET /orgs/{org}/memberships/{login}", func(w http.ResponseWriter, r *http.Request) {
		user(r)
		if strings.HasPrefix(r.PathValue("login"), "new-") {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": "active", "role": "member", "user": map[string]any{"id": 20, "login": r.PathValue("login")}})
	})
	mux.HandleFunc("GET /orgs/{org}/teams/{slug}/memberships/{login}", func(w http.ResponseWriter, r *http.Request) {
		user(r)
		role := "member"
		if r.PathValue("login") == "maintainer" {
			role = "maintainer"
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": "active", "role": role})
	})
	mux.HandleFunc("GET /orgs/{org}/invitations", func(w http.ResponseWriter, r *http.Request) {
		user(r)
		if page(r) == 1 {
			next(w, r, 1)
			writeJSON(w, http.StatusOK, []map[string]any{{"id": 44, "login": "pending"}})
			return
		}
		writeJSON(w, http.StatusOK, []map[string]any{{"id": 45, "login": nil, "email": "private@example.com"}})
	})
	mutation := func(w http.ResponseWriter, r *http.Request) {
		user(r)
		f.writes = append(f.writes, r.Method+" "+r.URL.Path)
		if f.writeStatus != 0 {
			writeJSON(w, f.writeStatus, map[string]string{"message": "private-detail token-secret"})
			return
		}
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.Contains(r.URL.Path, "/memberships/") {
			var body struct {
				Role string `json:"role"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				f.t.Errorf("decode membership mutation: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"state": "active", "role": body.Role})
			return
		}
		if strings.Contains(r.URL.Path, "/teams") {
			id := 4000
			if r.Method == http.MethodPatch {
				id = 3000
			}
			writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": "Platform Team", "slug": "github-returned-slug", "privacy": "closed"})
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{"id": 99})
	}
	for _, route := range []string{
		"POST /orgs/{org}/invitations", "DELETE /orgs/{org}/invitations/{id}",
		"DELETE /orgs/{org}/members/{login}", "PUT /orgs/{org}/memberships/{login}",
		"PUT /orgs/{org}/teams/{slug}/memberships/{login}", "DELETE /orgs/{org}/teams/{slug}/memberships/{login}",
		"POST /orgs/{org}/teams", "PATCH /orgs/{org}/teams/{slug}", "DELETE /orgs/{org}/teams/{slug}",
	} {
		mux.HandleFunc(route, mutation)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		before := len(f.writes)
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		if r.Header.Get("X-GitHub-Api-Version") != github.APIVersion {
			f.t.Errorf("%s %s without the pinned API version", r.Method, r.URL.Path)
		}
		if f.directoryStatus != 0 && (r.URL.Path == "/search/users" || strings.HasPrefix(r.URL.Path, "/orgs/")) {
			writeJSON(w, f.directoryStatus, map[string]string{"message": "private-detail token-secret private@example.com"})
			f.mu.Unlock()
			return
		}
		mux.ServeHTTP(w, r)
		callback := f.onWrite
		wrote := len(f.writes) > before
		f.mu.Unlock()
		if wrote && callback != nil {
			callback(r.Method + " " + r.URL.Path)
		}
	})
}

// seedActor grants a user access to acme and returns a session whose sealed token is token.
func (h *harness) seedActor(githubID int64, login, token string) string {
	h.t.Helper()
	ctx := context.Background()
	inst := &models.Installation{ID: adminInstallation, RepositorySelection: "all", Account: &models.Account{ID: adminAccount, Login: "acme", Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, h.pool, inst); err != nil {
		h.t.Fatal(err)
	}
	userID, err := identity.UpsertUser(ctx, h.pool, &models.User{ID: githubID, Login: login})
	if err != nil {
		h.t.Fatal(err)
	}
	if _, err := h.pool.Exec(ctx, `INSERT INTO user_installations (user_id, installation_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, adminInstallation); err != nil {
		h.t.Fatal(err)
	}
	return h.addSession(userID, token)
}

// addSession creates another session of an existing user with its own sealed token.
func (h *harness) addSession(userID int64, token string) string {
	h.t.Helper()
	sealer, err := secure.NewKeyring(1, bytes.Repeat([]byte{7}, 32), nil)
	if err != nil {
		h.t.Fatal(err)
	}
	session := secure.RandomToken()
	if err := identity.CreateSession(context.Background(), h.pool, identity.NewSession{
		IDHash: secure.Hash(session), UserID: userID, KeyVersion: sealer.Version(),
		TokenSealed: sealer.Seal([]byte(token), []byte(strconv.FormatInt(userID, 10))), ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		h.t.Fatal(err)
	}
	h.verifySessionGrants(session)
	return session
}

func (h *harness) userID(githubID int64) int64 {
	h.t.Helper()
	var id int64
	if err := h.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE github_id = $1`, githubID).Scan(&id); err != nil {
		h.t.Fatal(err)
	}
	return id
}

type adminError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type adminResult struct {
	TargetKind      string  `json:"target_kind"`
	TargetRef       string  `json:"target_ref"`
	Login           *string `json:"login"`
	Status          string  `json:"status"`
	Code            *string `json:"code"`
	Message         *string `json:"message"`
	PredictedStatus *string `json:"predicted_status"`
	PredictedCode   *string `json:"predicted_code"`
	ResultID        *int64  `json:"result_id"`
	ResultSlug      *string `json:"result_slug"`
}

type adminOperation struct {
	ID                string          `json:"id"`
	Kind              string          `json:"kind"`
	Mode              string          `json:"mode"`
	Status            string          `json:"status"`
	TeamSlug          *string         `json:"team_slug"`
	Role              *string         `json:"role"`
	PlanOf            *string         `json:"plan_of"`
	PlanExpiresAt     *time.Time      `json:"plan_expires_at"`
	CancelRequestedAt *time.Time      `json:"cancel_requested_at"`
	Payload           json.RawMessage `json:"payload"`
	TargetCount       int             `json:"target_count"`
	CompletedAt       *time.Time      `json:"completed_at"`
	Results           []adminResult   `json:"results"`
}

func adminHeaders(key string) map[string]string {
	return map[string]string{"Origin": appOrigin, "Idempotency-Key": key, "Content-Type": "application/json"}
}

func (h *harness) runAdministration(gh *adminGitHub, id string) {
	h.t.Helper()
	if err := h.administrationWork(gh, id); err != nil {
		h.t.Fatalf("administration worker: %v", err)
	}
}

func (h *harness) administrationWork(gh *adminGitHub, id string) error {
	h.t.Helper()
	keyring, err := secure.NewKeyring(1, bytes.Repeat([]byte{7}, 32), nil)
	if err != nil {
		h.t.Fatal(err)
	}
	var installationID int64
	if err := h.worker.QueryRow(context.Background(), `SELECT (args->>'installation_id')::bigint FROM river_job WHERE kind='administer_organization' AND args->>'operation_id'=$1`, id).Scan(&installationID); err != nil {
		h.t.Fatal(err)
	}
	worker := &adminworker.Worker{
		Pool: h.worker, GitHub: gh.client, Keyring: keyring, Now: time.Now,
		Log: slog.New(slog.DiscardHandler), WriteInterval: time.Nanosecond,
	}
	return worker.Work(context.Background(), &river.Job[queue.AdministerOrganization]{Args: queue.AdministerOrganization{OperationID: id, InstallationID: installationID}})
}
