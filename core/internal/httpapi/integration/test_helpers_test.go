package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const (
	appOrigin     = "https://app.example.test"
	webhookSecret = "test-webhook-secret"
)

type harness struct {
	t      *testing.T
	pool   *pgxpool.Pool
	api    *pgxpool.Pool
	worker *pgxpool.Pool
	system *pgxpool.Pool
	srv    http.Handler
	router routers.Router
	server *httpapi.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWithGitHub(t, &config.GitHub{
		WebhookSecret: []byte(webhookSecret), APIBaseURL: "http://127.0.0.1:1", WebBaseURL: "http://127.0.0.1:1",
	})
}

func newHarnessWithGitHub(t *testing.T, gh *config.GitHub) *harness {
	t.Helper()
	return newHarnessWithScorer(t, gh, testScorer())
}

func newHarnessWithScorer(t *testing.T, gh *config.GitHub, runner *scorer.Runner) *harness {
	t.Helper()
	pool := testdb.New(t)
	apiPool := testdb.API(t, pool)
	workerPool := testdb.Worker(t, pool)
	systemPool := testdb.System(t, pool)
	jobClient, err := queue.NewInsertClient(apiPool)
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := secure.NewKeyring(1, bytes.Repeat([]byte{7}, 32), nil)
	if err != nil {
		t.Fatal(err)
	}
	origin, _ := url.Parse(appOrigin)
	cfg := &config.Config{AppOrigin: origin, CookieSecure: true, SessionTTL: time.Hour, GitHub: gh}
	s := &httpapi.Server{
		Pool: apiPool, SystemPool: systemPool, Jobs: jobClient, Keyring: sealer, Cfg: cfg, GitHub: github.New(gh),
		Identity: identity.NewSystem(systemPool), Deliveries: webhooks.NewSystem(systemPool),
		Log: slog.New(slog.DiscardHandler), Now: time.Now, Scorer: runner,
	}

	router, err := contractRouter()
	if err != nil {
		t.Fatalf("contract: %v", err)
	}
	return &harness{t: t, pool: pool, api: apiPool, worker: workerPool, system: systemPool, srv: s.Handler(), router: router, server: s}
}

// contractRouter parses and validates the contract once per test binary; the router is read-only.
var contractRouter = sync.OnceValues(func() (routers.Router, error) {
	// v1.yaml indexes the per-domain files under paths/ and components/.
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile("../../../../contracts/openapi/v1.yaml")
	if err != nil {
		return nil, fmt.Errorf("load: %w", err)
	}
	if err := doc.Validate(context.Background()); err != nil {
		return nil, fmt.Errorf("invalid: %w", err)
	}
	return gorillamux.NewRouter(doc)
})

// testScorer runs the binary that `make test` builds and exports as SCORING_BIN.
func testScorer() *scorer.Runner {
	return scorer.New(os.Getenv("SCORING_BIN"), 2, 5*time.Second)
}

// with returns a copy that reports failures on t, for use inside a subtest.
func (h *harness) with(t *testing.T) *harness {
	t.Helper()
	c := *h
	c.t = t
	return &c
}

// do sends a request and validates the response against the OpenAPI contract.
func (h *harness) do(method, path, session string, body []byte, hdr map[string]string) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if session != "" {
		req.AddCookie(&http.Cookie{Name: "__Host-gitorgasm_session", Value: session})
	}
	// A score body is JSON unless the caller names a Content-Type; an empty value sends none.
	if _, named := hdr["Content-Type"]; body != nil && !named && strings.Contains(path, "/scores/") {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		if k == "Content-Type" && v == "" {
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)

	route, params, err := h.router.FindRoute(req)
	if err != nil {
		h.t.Fatalf("%s %s is not in the contract: %v", method, path, err)
	}
	// default would accept any status, so each returned status must be listed for the operation.
	if route.Operation.Responses.Value(strconv.Itoa(rec.Code)) == nil {
		h.t.Fatalf("%s %s returned %d, which its operation does not document\nbody: %s", method, path, rec.Code, rec.Body.String())
	}
	if rec.Code == http.StatusNotModified && rec.Body.Len() != 0 {
		h.t.Fatalf("%s %s returned 304 with a body", method, path)
	}
	in := &openapi3filter.RequestValidationInput{
		Request: req, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc},
	}
	out := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: in, Status: rec.Code, Header: rec.Header(),
		Body:    io.NopCloser(bytes.NewReader(rec.Body.Bytes())),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	if err := openapi3filter.ValidateResponse(context.Background(), out); err != nil {
		h.t.Fatalf("%s %s response violates the contract: %v\nbody: %s", method, path, err, rec.Body.String())
	}
	return rec
}

func (h *harness) exec(sql string, args ...any) {
	h.t.Helper()
	if _, err := h.pool.Exec(context.Background(), sql, args...); err != nil {
		h.t.Fatalf("exec %q: %v", sql, err)
	}
}

// seedTenant grants a user access to an organization installation with repositories.
func (h *harness) seedTenant(userGitHubID int64, org string, orgID, instID int64, repoNames ...string) string {
	h.t.Helper()
	ctx := context.Background()
	userID, err := identity.UpsertUser(ctx, h.pool, &models.User{ID: userGitHubID, Login: "user" + org})
	if err != nil {
		h.t.Fatal(err)
	}
	inst := &models.Installation{ID: instID, RepositorySelection: "all", Account: &models.Account{ID: orgID, Login: org, Type: "Organization"}}
	if err := tenancy.UpsertInstallation(ctx, h.pool, inst); err != nil {
		h.t.Fatal(err)
	}
	if err := tenancy.ReplaceUserInstallations(ctx, h.pool, userID, []int64{instID}); err != nil {
		h.t.Fatal(err)
	}
	repos := make([]models.Repository, len(repoNames))
	for i, n := range repoNames {
		repos[i] = models.Repository{ID: instID*1000 + int64(i), Name: n, FullName: org + "/" + n, Owner: models.Owner{ID: orgID, Login: org}, Visibility: "private", Private: true}
	}
	if err := tenancy.UpsertRepositories(ctx, h.pool, instID, repos, time.Now()); err != nil {
		h.t.Fatal(err)
	}
	session := secure.RandomToken()
	keyring, err := secure.NewKeyring(1, bytes.Repeat([]byte{7}, 32), nil)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := identity.CreateSession(ctx, h.pool, identity.NewSession{
		IDHash: secure.Hash(session), UserID: userID, KeyVersion: keyring.Version(),
		TokenSealed: keyring.Seal([]byte("fixture-user-token"), []byte(strconv.FormatInt(userID, 10))), ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		h.t.Fatal(err)
	}
	h.verifySessionGrants(session)
	return session
}

// dropGrants removes matching grants from the user-wide set and from every session, as losing
// access on GitHub and re-verifying does.
func (h *harness) dropGrants(where string, args ...any) {
	h.t.Helper()
	h.exec(`DELETE FROM user_installations WHERE `+where, args...)
	h.exec(`DELETE FROM session_installations WHERE `+where, args...)
}

// addGrant grants an installation to a user and to each of the user's live sessions.
func (h *harness) addGrant(userID, installationID int64) {
	h.t.Helper()
	h.exec(`INSERT INTO user_installations (user_id, installation_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, installationID)
	h.exec(`INSERT INTO session_installations (session_id_hash, user_id, installation_id)
		SELECT id_hash, user_id, $2 FROM sessions WHERE user_id = $1 ON CONFLICT DO NOTHING`, userID, installationID)
}

// verifySessionGrants records the user's current grants as verified by this session, as a
// successful sign-in does.
func (h *harness) verifySessionGrants(session string) {
	h.t.Helper()
	h.exec(`WITH s AS (UPDATE sessions SET session_grants_verified_at = now() WHERE id_hash = $1 RETURNING id_hash, user_id)
		INSERT INTO session_installations (session_id_hash, user_id, installation_id)
		SELECT s.id_hash, s.user_id, ui.installation_id FROM s JOIN user_installations ui ON ui.user_id = s.user_id
		ON CONFLICT DO NOTHING`, secure.Hash(session))
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return v
}
