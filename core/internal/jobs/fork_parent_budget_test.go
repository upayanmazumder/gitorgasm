package jobs_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// parentLimit and parentRotation mirror the sync's bound on parent reads and its rotation of stored parents.
const (
	parentLimit    = 100
	parentRotation = 7
)

// dueAt returns noon UTC of the first day from today on which the sync checks the stored parent of repositoryID again.
func dueAt(repositoryID int64) time.Time {
	day := time.Now().UTC().Unix() / 86400
	for (day+repositoryID)%parentRotation != 0 {
		day++
	}
	return time.Unix(day*86400, 0).UTC().Add(12 * time.Hour)
}

// forkSyncer syncs on a day on which the stored parent of acme/fork and acme/other is checked again.
func forkSyncer(t *testing.T, pool *pgxpool.Pool, gh *github.Client) *sync.Worker {
	t.Helper()
	at := dueAt(forkRepoID)
	return &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: func() time.Time { return at }}
}

// forksGitHub lists the forks acme/f<id> of ids. Each fork's parent is the public up/f<id>, or the private
// up/shared when shared is set.
type forksGitHub struct {
	mu     gosync.Mutex
	ids    []int64
	shared bool
	// answer returns the status of the n-th fork read since the last reset, or 0 to serve it.
	answer func(n int) int
	// shareAnswer returns the status of the n-th read of up/shared, or 0 to serve it.
	shareAnswer func(n int) int
	// onRead runs before a fork read is answered.
	onRead func()
	// pageSize splits the listing into pages of this many repositories when it is set.
	pageSize int
	reads    []int64 // fork IDs in the order they were read
	shares   int     // reads of up/shared
}

func (f *forksGitHub) reset() ([]int64, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reads, shares := f.reads, f.shares
	f.reads, f.shares = nil, 0
	return reads, shares
}

func (f *forksGitHub) handler() http.Handler {
	repo := func(id int64) map[string]any {
		return map[string]any{"id": id, "name": fmt.Sprintf("f%d", id), "full_name": fmt.Sprintf("acme/f%d", id),
			"owner": map[string]any{"id": 100, "login": "acme"}, "private": false, "fork": true, "archived": false,
			"visibility": "public", "default_branch": "dev", "created_at": "2020-01-01T00:00:00Z",
			"pushed_at": "2026-10-01T00:00:00Z", "updated_at": "2026-10-02T00:00:00Z"}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app/installations/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":%s,"repository_selection":"all","permissions":{"metadata":"read"},"suspended_at":null,
			"account":{"id":100,"login":"acme","type":"Organization","avatar_url":"https://a.example/acme"}}`, r.PathValue("id"))
	})
	mux.HandleFunc("POST /app/installations/{id}/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"token":"ghs_test","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	})
	mux.HandleFunc("GET /installation/repositories", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		ids, size := f.ids, f.pageSize
		f.mu.Unlock()
		if size == 0 {
			size = len(ids) + 1
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		repositories := []any{}
		for _, id := range ids[min((page-1)*size, len(ids)):min(page*size, len(ids))] {
			repositories = append(repositories, repo(id))
		}
		if page*size < len(ids) {
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/installation/repositories?per_page=%d&page=%d>; rel="next"`, r.Host, size, page+1))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(ids), "repository_selection": "all", "repositories": repositories})
	})
	mux.HandleFunc("GET /repos/up/shared", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.shares++
		n, answer := f.shares, f.shareAnswer
		f.mu.Unlock()
		if answer != nil {
			if status := answer(n); status != 0 {
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"failed"}`))
				return
			}
		}
		_, _ = w.Write([]byte(`{"id":500,"name":"shared","full_name":"up/shared","owner":{"id":500,"login":"up"},"private":true,"default_branch":"main"}`))
	})
	mux.HandleFunc("GET /repos/acme/{name}", func(w http.ResponseWriter, r *http.Request) {
		var id int64
		if _, err := fmt.Sscanf(r.PathValue("name"), "f%d", &id); err != nil {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
			return
		}
		f.mu.Lock()
		f.reads = append(f.reads, id)
		n, answer, onRead, shared := len(f.reads), f.answer, f.onRead, f.shared
		f.mu.Unlock()
		if onRead != nil {
			onRead()
		}
		if answer != nil {
			if status := answer(n); status != 0 {
				w.Header().Set("Retry-After", "60")
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"failed"}`))
				return
			}
		}
		parent := fmt.Sprintf(`{"full_name":"up/f%d","default_branch":"main"}`, id)
		if shared {
			parent = `{"full_name":"up/shared","default_branch":"main","private":true}`
		}
		body, _ := json.Marshal(repo(id))
		_, _ = w.Write([]byte(strings.TrimSuffix(string(body), "}") + `,"parent":` + parent + `}`))
	})
	return mux
}

func forksSetup(t *testing.T, f *forksGitHub) (*pgxpool.Pool, *github.Client) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f.handler())
	t.Cleanup(srv.Close)
	gh := github.New(&config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL, RequestTimeout: 5 * time.Second})
	pool := testdb.New(t)
	seedStale(t, pool)
	return pool, gh
}

func forkIDs(from int64, n int) []int64 {
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = from + int64(i)
	}
	return ids
}

// unresolvedForks counts the listed forks without a stored parent.
func unresolvedForks(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM repositories WHERE fork AND parent_full_name IS NULL`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// queuedCollections counts the queued full collections and clears them.
func queuedCollections(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `WITH gone AS (DELETE FROM river_job WHERE kind = 'ingest_contributions' RETURNING 1)
		SELECT count(*) FROM gone`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func snoozed(err error) bool {
	_, ok := errors.AsType[*river.JobSnoozeError](err)
	return ok
}

// queuedSyncs counts the queued syncs of the installation and clears them.
func queuedSyncs(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `WITH gone AS (DELETE FROM river_job WHERE kind = 'sync_installation' RETURNING 1)
		SELECT count(*) FROM gone`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A sync reads at most parentLimit repositories for fork parents. Forks without a stored parent come first, and one
// past the limit leaves the collection to the next sync, which it queues; stored parents are checked again over
// parentRotation days, each sync within the limit.
func TestForkParentLookupsStayWithinTheLimit(t *testing.T) {
	f := &forksGitHub{ids: forkIDs(1000, 150)}
	pool, gh := forksSetup(t, f)
	day := dueAt(0)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: func() time.Time { return day }}

	err := work(t, syncer)
	reads, _ := f.reset()
	if err != nil || len(reads) > parentLimit || unresolvedForks(t, pool) != 150-len(reads) || queuedCollections(t, pool) != 0 ||
		queuedSyncs(t, pool) != 1 {
		t.Fatalf("first sync of 150 new forks = %v after %d reads, %d unresolved; want the next sync within %d reads and no collection",
			err, len(reads), unresolvedForks(t, pool), parentLimit)
	}
	if err := work(t, syncer); err != nil {
		t.Fatalf("second sync = %v, want nil", err)
	}
	if reads, _ := f.reset(); len(reads) > parentLimit || unresolvedForks(t, pool) != 0 || queuedCollections(t, pool) != 1 {
		t.Fatalf("second sync read %d parents and left %d forks unresolved", len(reads), unresolvedForks(t, pool))
	}

	checked := map[int64]bool{}
	for i := range parentRotation {
		at := day.Add(time.Duration(i) * 24 * time.Hour)
		syncer.Now = func() time.Time { return at }
		for range 2 {
			if err := work(t, syncer); err != nil {
				t.Fatal(err)
			}
			reads, _ := f.reset()
			if len(reads) > parentLimit {
				t.Fatalf("sync on day %d read %d parents, want at most %d", i, len(reads), parentLimit)
			}
			for _, id := range reads {
				checked[id] = true
			}
		}
	}
	if len(checked) != 150 {
		t.Fatalf("%d of 150 stored parents were checked again within %d days", len(checked), parentRotation)
	}
}

// A rate limit stops the lookups, and a fork without a stored parent then fails the sync instead of being collected
// as if it were no fork; a fork with a stored parent keeps it.
func TestRateLimitedParentLookupFailsSyncOfNewFork(t *testing.T) {
	f := &forksGitHub{ids: []int64{1000}}
	pool, gh := forksSetup(t, f)
	at := dueAt(1000)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: func() time.Time { return at }}
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	queuedCollections(t, pool)
	f.reset()
	f.mu.Lock()
	f.ids = []int64{1000, 1001}
	f.answer = func(n int) int {
		if n == 1 {
			return http.StatusTooManyRequests
		}
		return 0
	}
	f.mu.Unlock()
	err := work(t, syncer)
	if err == nil || unresolvedForks(t, pool) != 1 || queuedCollections(t, pool) != 0 {
		t.Fatalf("sync after a rate limit = %v with %d unresolved forks, want an error and no collection", err, unresolvedForks(t, pool))
	}
	f.mu.Lock()
	f.answer = nil
	f.mu.Unlock()
	if err := work(t, syncer); err != nil || unresolvedForks(t, pool) != 0 {
		t.Fatalf("sync after the rate limit = %v with %d unresolved forks", err, unresolvedForks(t, pool))
	}
}

// A failure of the request budget's storage is no answer about the fork, so it fails the sync at once.
func TestParentLookupBudgetFailureFailsSync(t *testing.T) {
	f := &forksGitHub{ids: []int64{1000, 1000 + parentRotation}}
	pool, gh := forksSetup(t, f)
	at := dueAt(1000)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: func() time.Time { return at }}
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	f.reset()
	budget := &flaggedBudget{}
	gh.SetInstallationRequestBudget(budget)
	f.mu.Lock()
	f.onRead = func() { budget.fail.Store(true) }
	f.mu.Unlock()
	err := work(t, syncer)
	if reads, _ := f.reset(); !errors.Is(err, context.DeadlineExceeded) || len(reads) != 1 {
		t.Fatalf("sync with a failed budget write = %v after %d reads, want the budget error after one", err, len(reads))
	}
}

// A private parent that several forks share is read once per sync.
func TestSharedPrivateParentIsReadOncePerSync(t *testing.T) {
	f := &forksGitHub{ids: forkIDs(1000, 3), shared: true}
	pool, gh := forksSetup(t, f)
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}); err != nil {
		t.Fatal(err)
	}
	if reads, shares := f.reset(); len(reads) != 3 || shares != 1 {
		t.Fatalf("3 forks of one private parent made %d fork reads and %d parent reads, want 3 and 1", len(reads), shares)
	}
	var stored int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM repositories WHERE fork AND parent_full_name = 'up/shared'
		AND parent_default_branch = 'main'`).Scan(&stored); err != nil || stored != 3 {
		t.Fatalf("forks stored with up/shared@main = %d (%v), want 3", stored, err)
	}
}

// Forks left past the limit do not change what the sync that listed them reports: it counts every repository it
// added and removed, queues one next sync, and the collection waits until the last fork has its parent.
func TestDeferredParentLookupsKeepTheSyncDelta(t *testing.T) {
	f := &forksGitHub{ids: forkIDs(1000, 250), pageSize: 100}
	pool, gh := forksSetup(t, f)
	at := dueAt(0)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh, Now: func() time.Time { return at }}
	collections := 0
	for i := 0; collections == 0; i++ {
		if i == 5 {
			t.Fatalf("no collection after %d syncs, %d forks unresolved", i, unresolvedForks(t, pool))
		}
		if err := work(t, syncer); err != nil && !snoozed(err) {
			t.Fatal(err)
		}
		f.reset()
		collections = queuedCollections(t, pool)
		if collections > 0 && unresolvedForks(t, pool) != 0 {
			t.Fatalf("sync %d queued a collection with %d forks unresolved", i, unresolvedForks(t, pool))
		}
		at = at.Add(2 * time.Minute)
	}
	if collections != 1 {
		t.Fatalf("queued %d collections, want 1", collections)
	}
	// Each sync that left forks queued the next one, and the second joined the first's.
	if n := queuedSyncs(t, pool); n != 1 {
		t.Fatalf("queued %d syncs, want 1", n)
	}
	notes := notifyJobs(t, pool, "org_repositories_changed")
	bodies := slices.Collect(maps.Values(notes))
	if len(bodies) != 1 || bodies[0] != "250 repositories added, 1 removed." {
		t.Fatalf("repository change notices = %q, want one with 250 added and 1 removed", bodies)
	}
}

// A rate limit stops the lookups of the forks without a stored parent that come after it on the page.
func TestRateLimitedPrivateParentStopsLaterLookups(t *testing.T) {
	f := &forksGitHub{ids: forkIDs(1000, 2), shared: true, shareAnswer: func(n int) int {
		if n == 1 {
			return http.StatusTooManyRequests
		}
		return 0
	}}
	pool, gh := forksSetup(t, f)
	err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh})
	if reads, _ := f.reset(); !snoozed(err) || len(reads) != 1 || queuedCollections(t, pool) != 0 {
		t.Fatalf("sync after a rate-limited parent read = %v after %d fork reads, want the rate limit after one and no collection",
			err, len(reads))
	}
}
