package githubbudget

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func budgetStores(t *testing.T) (*pgxpool.Pool, *Store, *Store) {
	t.Helper()
	owner := testdb.New(t)
	if _, err := owner.Exec(t.Context(), `
		INSERT INTO accounts (github_id, login, type) VALUES (1, 'first', 'Organization'), (2, 'second', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (1, 1, 'all'), (2, 2, 'all');
	`); err != nil {
		t.Fatal(err)
	}
	pool := testdb.System(t, owner)
	replica, err := pgxpool.NewWithConfig(t.Context(), pool.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(replica.Close)
	return owner, New(pool), New(replica)
}

func reserve(t *testing.T, store *Store, id int64, blocked bool) int64 {
	t.Helper()
	generation, delay, err := store.Reserve(t.Context(), id, github.ResourceCore)
	if err != nil || (delay > 0) != blocked {
		t.Fatalf("reserve installation %d: delay = %s, error = %v; want blocked = %t", id, delay, err, blocked)
	}
	return generation
}

func observe(t *testing.T, store *Store, generation int64, observation github.BudgetObservation) {
	t.Helper()
	if err := store.Observe(t.Context(), 1, github.ResourceCore, generation, observation); err != nil {
		t.Fatal(err)
	}
}

func TestInstallationBudgetConcurrentReservation(t *testing.T) {
	_, first, second := budgetStores(t)
	resetAt := time.Now().Add(time.Hour).Truncate(time.Second)
	observe(t, first, reserve(t, first, 1, false), github.BudgetObservation{ResetAt: resetAt, Remaining: 3})

	const requests = 24
	start := make(chan struct{})
	results := make(chan error, requests)
	var admitted atomic.Int32
	for i := range requests {
		store := first
		if i%2 == 0 {
			store = second
		}
		go func() {
			<-start
			_, delay, err := store.Reserve(t.Context(), 1, github.ResourceCore)
			if err == nil && delay == 0 {
				admitted.Add(1)
			}
			results <- err
		}()
	}
	close(start)
	for range requests {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if got := admitted.Load(); got != 3 {
		t.Fatalf("replicas admitted %d requests with 3 remaining", got)
	}
	reserve(t, second, 2, false)
}

func TestInstallationBudgetResetRejectsStaleObservations(t *testing.T) {
	owner, first, second := budgetStores(t)
	resetAt := time.Now().Add(time.Hour).Truncate(time.Second)
	older := reserve(t, first, 1, false)
	newer := reserve(t, second, 1, false)
	observe(t, second, newer, github.BudgetObservation{ResetAt: resetAt, Remaining: 2})
	observe(t, first, older, github.BudgetObservation{ResetAt: resetAt, Remaining: 9})
	reserve(t, second, 1, false) // One of the two slots covered the unresolved request at first observation.
	reserve(t, first, 1, true)

	if _, err := owner.Exec(t.Context(), `UPDATE installation_request_budgets
		SET reset_at = statement_timestamp() - interval '1 second' WHERE installation_id = 1`); err != nil {
		t.Fatal(err)
	}
	nextReset := resetAt.Add(time.Hour)
	// Crossing the boundary also prevents the old generation from imposing a different reset as a cooldown.
	observe(t, first, older, github.BudgetObservation{ResetAt: nextReset, Remaining: 0})
	current := reserve(t, second, 1, false)
	// An old response cannot pre-seed or block the next generation, even if its reset looks current.
	observe(t, first, older, github.BudgetObservation{ResetAt: nextReset, Remaining: 0})
	observe(t, second, current, github.BudgetObservation{ResetAt: nextReset, Remaining: 1})
	reserve(t, first, 1, false)
	reserve(t, second, 1, true)
}

func TestInstallationBudgetSharedRetryWindow(t *testing.T) {
	owner, first, second := budgetStores(t)
	start := time.Now().Truncate(time.Second)
	reset := start.Add(30 * time.Minute)
	retry := start.Add(time.Hour)
	a := reserve(t, first, 1, false)
	b := reserve(t, second, 1, false)
	observe(t, second, b, github.BudgetObservation{ResetAt: reset, Remaining: 0, RetryUntil: retry})
	observe(t, first, a, github.BudgetObservation{RetryUntil: start.Add(time.Minute)})

	_, delay, err := first.Reserve(t.Context(), 1, github.ResourceCore)
	if err != nil || delay < 59*time.Minute || delay > time.Hour {
		t.Fatalf("older retry shortened the shared delay: %s, %v", delay, err)
	}
	reserve(t, second, 2, false)

	if _, err := owner.Exec(t.Context(), `UPDATE installation_request_budgets
		SET reset_at = statement_timestamp() - interval '1 second' WHERE installation_id = 1`); err != nil {
		t.Fatal(err)
	}
	reserve(t, second, 1, true) // Primary expiry does not clear a live secondary cooldown.
	if _, err := owner.Exec(t.Context(), `UPDATE installation_request_budgets
		SET retry_until = statement_timestamp() - interval '1 second' WHERE installation_id = 1`); err != nil {
		t.Fatal(err)
	}
	reserve(t, first, 1, false)
}

func TestInstallationBudgetUsesInstallationResponsesOnly(t *testing.T) {
	owner, first, second := budgetStores(t)
	var mints, requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/installations/1/access_tokens":
			if mints.Add(1) == 1 {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("Retry-After", "600")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = fmt.Fprint(w, `{}`)
				return
			}
			_, _ = fmt.Fprintf(w, `{"token":"test-installation-token","expires_at":%q}`, time.Now().Add(time.Hour).Format(time.RFC3339))
		case "/repos/acme/project/commits", "/repos/acme/project/issues":
			if r.Header.Get("Authorization") != "Bearer test-installation-token" {
				t.Error("collection did not use the installation token")
			}
			if requests.Add(1) == 1 {
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = fmt.Fprint(w, `{"message":"secondary rate limit"}`)
				return
			}
			w.Header().Set("X-RateLimit-Resource", "core")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
			_, _ = fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected endpoint: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.GitHub{AppID: 13, PrivateKey: key, APIBaseURL: server.URL, RequestTimeout: time.Second}
	clientA, clientB := github.New(cfg), github.New(cfg)
	clientA.SetInstallationRequestBudget(first)
	clientB.SetInstallationRequestBudget(second)

	assertRateLimited := func(client *github.Client, path string, wantStatus int, minDelay time.Duration) {
		t.Helper()
		_, err := client.GetInstallationPage(t.Context(), 1, path, "test-collection", nil)
		var limit *github.APIError
		if !errors.As(err, &limit) || limit.Kind != github.KindRateLimited || limit.Status != wantStatus || limit.RetryAfter < minDelay {
			t.Fatalf("request %s: got %v (%+v), want status %d and retry at least %s", path, err, limit, wantStatus, minDelay)
		}
	}
	assertRateLimited(clientA, "/repos/acme/project/commits", http.StatusTooManyRequests, 10*time.Minute)
	assertRateLimited(clientA, "/repos/acme/project/commits", http.StatusTooManyRequests, 2*time.Minute)
	assertRateLimited(clientB, "/repos/acme/project/issues", 0, 119*time.Second)
	if got := requests.Load(); got != 1 {
		t.Fatalf("dispatched %d collection requests; want only the one before cooldown", got)
	}

	if _, err := owner.Exec(t.Context(), `UPDATE installation_request_budgets
		SET retry_until = statement_timestamp() - interval '1 second' WHERE installation_id = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := clientB.GetInstallationPage(t.Context(), 1, "/repos/acme/project/issues", "test-collection", nil); err != nil {
		t.Fatal(err)
	}
	assertRateLimited(clientA, "/repos/acme/project/commits", 0, 59*time.Minute)
	if got := requests.Load(); got != 2 {
		t.Fatalf("dispatched %d collection requests after reported primary exhaustion", got)
	}
}

func TestInstallationBudgetResourcesAreIndependent(t *testing.T) {
	_, first, second := budgetStores(t)
	resetAt := time.Now().Add(time.Hour).Truncate(time.Second)
	exhaust := func(store *Store, id int64, resource github.RateResource) {
		t.Helper()
		generation, delay, err := store.Reserve(t.Context(), id, resource)
		if err != nil || delay > 0 {
			t.Fatalf("reserve %s for installation %d: delay = %s, error = %v", resource, id, delay, err)
		}
		if err := store.Observe(t.Context(), id, resource, generation, github.BudgetObservation{ResetAt: resetAt, Remaining: 0}); err != nil {
			t.Fatal(err)
		}
	}
	blocked := func(store *Store, id int64, resource github.RateResource, want bool) {
		t.Helper()
		_, delay, err := store.Reserve(t.Context(), id, resource)
		if err != nil || (delay > 0) != want {
			t.Fatalf("reserve %s for installation %d: delay = %s, error = %v; want blocked = %t", resource, id, delay, err, want)
		}
	}

	exhaust(first, 1, github.ResourceGraphQL)
	blocked(second, 1, github.ResourceGraphQL, true)
	blocked(second, 1, github.ResourceCore, false)

	exhaust(first, 2, github.ResourceCore)
	blocked(second, 2, github.ResourceCore, true)
	blocked(second, 2, github.ResourceGraphQL, false)
	blocked(second, 1, github.ResourceGraphQL, true) // Another installation's window does not release this one.

	if _, _, err := first.Reserve(t.Context(), 1, "search"); err == nil {
		t.Fatal("reserved a resource without a budget table")
	}
	if err := first.Observe(t.Context(), 1, "search", 0, github.BudgetObservation{}); err == nil {
		t.Fatal("observed a resource without a budget table")
	}
}

func TestInstallationBudgetObserveNeverUnderflowsPending(t *testing.T) {
	owner, first, _ := budgetStores(t)
	gen, delay, err := first.Reserve(t.Context(), 1, github.ResourceCore)
	if err != nil || delay > 0 {
		t.Fatalf("reserve: delay=%s err=%v", delay, err)
	}
	// Observing twice without a ResetAt (pending already 0) must clamp pending to 0 instead of violating CHECK (pending >= 0).
	if err := first.Observe(t.Context(), 1, github.ResourceCore, gen, github.BudgetObservation{}); err != nil {
		t.Fatalf("first unseeded observe: %v", err)
	}
	if err := first.Observe(t.Context(), 1, github.ResourceCore, gen, github.BudgetObservation{}); err != nil {
		t.Fatalf("second unseeded observe: %v", err)
	}
	var pending int64
	if err := owner.QueryRow(t.Context(), `SELECT pending FROM installation_request_budgets WHERE installation_id = 1`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("pending = %d, want 0", pending)
	}
}
