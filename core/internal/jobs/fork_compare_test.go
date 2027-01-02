package jobs_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	gosync "sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const forkRepoID = 100

// forkGitHub serves the fork acme/fork, whose parent and second compare page can change, and optionally a second
// fork, acme/other, of the same parent.
type forkGitHub struct {
	mu           gosync.Mutex
	parent       string // full-repository parent JSON, or "" when the parent is not visible
	secondPage   int    // status of the second compare page
	repoStatus   int    // status of the fork's own repository read, or 0 to serve it
	parentStatus int    // status of the parent's own repository read, or 0 to serve it
	other        bool   // list acme/other too
	reads        map[string]int
}

func (f *forkGitHub) read(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads[path]
}

func (f *forkGitHub) set(fn func(*forkGitHub)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f)
}

func (f *forkGitHub) handler(t *testing.T) http.Handler {
	t.Helper()
	commit := func(sha string) map[string]any {
		return map[string]any{"sha": sha, "author": map[string]any{"id": 7, "login": "alice", "type": "User"},
			"commit": map[string]any{"committer": map[string]any{"date": time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)}}}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app/installations/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"id":%s,"repository_selection":"all","permissions":{"metadata":"read"},"suspended_at":null,
			"account":{"id":100,"login":"acme","type":"Organization","avatar_url":"https://a.example/acme"}}`, r.PathValue("id"))
	})
	mux.HandleFunc("POST /app/installations/{id}/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"token":"ghs_test","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	})
	fork := map[string]any{"id": forkRepoID, "name": "fork", "full_name": "acme/fork", "owner": map[string]any{"id": 100, "login": "acme"},
		"private": false, "fork": true, "archived": false, "visibility": "public", "default_branch": "dev",
		"created_at": "2020-01-01T00:00:00Z", "pushed_at": "2026-10-01T00:00:00Z", "updated_at": "2026-10-02T00:00:00Z"}
	other := maps.Clone(fork)
	other["id"], other["name"], other["full_name"] = forkRepoID+1, "other", "acme/other"
	mux.HandleFunc("GET /installation/repositories", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		repositories := []any{fork}
		if f.other {
			repositories = append(repositories, other)
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"total_count": len(repositories), "repository_selection": "all", "repositories": repositories})
	})
	failed := func(w http.ResponseWriter, status int) {
		if status == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "60")
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"failed"}`))
	}
	for _, repo := range []map[string]any{fork, other} {
		mux.HandleFunc("GET /repos/"+repo["full_name"].(string), func(w http.ResponseWriter, r *http.Request) {
			f.mu.Lock()
			if f.reads == nil {
				f.reads = map[string]int{}
			}
			f.reads[r.URL.Path]++
			parent, status := f.parent, f.repoStatus
			f.mu.Unlock()
			if status != 0 {
				failed(w, status)
				return
			}
			body, _ := json.Marshal(repo)
			if parent != "" {
				body = []byte(strings.TrimSuffix(string(body), "}") + `,"parent":` + parent + `}`)
			}
			_, _ = w.Write(body)
		})
	}
	mux.HandleFunc("GET /repos/up/fork", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		if f.reads == nil {
			f.reads = map[string]int{}
		}
		f.reads[r.URL.Path]++
		status := f.parentStatus
		f.mu.Unlock()
		if status != 0 {
			failed(w, status)
			return
		}
		_, _ = w.Write([]byte(`{"id":500,"name":"fork","full_name":"up/fork","owner":{"id":500,"login":"up"},"private":true,"default_branch":"main"}`))
	})
	mux.HandleFunc("GET /repos/acme/fork/compare/{basehead}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("basehead") != "up:main...acme:dev" {
			t.Errorf("compare refs = %s", r.PathValue("basehead"))
		}
		f.mu.Lock()
		status := f.secondPage
		f.mu.Unlock()
		var commits []map[string]any
		if r.URL.Query().Get("page") == "1" {
			for i := range 100 {
				commits = append(commits, commit(fmt.Sprintf("c%03d", i)))
			}
		} else {
			if status != 0 {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`{"message":"Not Found"}`))
				return
			}
			commits = append(commits, commit("last"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"commits": commits})
	})
	// Pull request 5 of the fork merged an hour ago, so its source refreshes the fork's commits.
	mux.HandleFunc("GET /repos/acme/fork/pulls/5", func(w http.ResponseWriter, r *http.Request) {
		at := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 50, "number": 5, "state": "closed",
			"user": map[string]any{"id": 7, "login": "alice", "type": "User"}, "merged_by": map[string]any{"id": 8, "login": "bob", "type": "User"},
			"base":       map[string]any{"ref": "dev", "repo": map[string]any{"id": forkRepoID}},
			"created_at": at, "updated_at": at, "closed_at": at, "merged_at": at})
	})
	mux.HandleFunc("GET /repos/acme/fork/pulls/5/reviews", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("[]")) })
	mux.HandleFunc("GET /repos/acme/fork/issues/5/timeline", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("[]")) })
	mux.HandleFunc("POST /graphql", func(w http.ResponseWriter, r *http.Request) {
		var query struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&query)
		repository := map[string]any{}
		for i := 0; ; i++ {
			alias := "c" + strconv.Itoa(i)
			sha, ok := query.Variables[alias].(string)
			if !ok {
				break
			}
			repository[alias] = map[string]any{"oid": sha, "additions": 0, "deletions": 0,
				"associatedPullRequests": map[string]any{"pageInfo": map[string]any{"hasNextPage": false}, "nodes": []any{}}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": repository}})
	})
	return mux
}

func forkTestSetup(t *testing.T, f *forkGitHub) (*pgxpool.Pool, *github.Client) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	gh := github.New(&config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL, RequestTimeout: 5 * time.Second})
	pool := testdb.New(t)
	seedStale(t, pool)
	return pool, gh
}

// forkParent returns the fork's stored parent as name@branch, or <unresolved> before any lookup.
func forkParent(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var name, branch *string
	if err := pool.QueryRow(t.Context(), `SELECT parent_full_name, parent_default_branch FROM repositories WHERE github_id = $1`, forkRepoID).Scan(&name, &branch); err != nil {
		t.Fatal(err)
	}
	if name == nil {
		return "<unresolved>"
	}
	if branch == nil {
		return *name
	}
	return *name + "@" + *branch
}

// commitRecounts returns how many full-history recounts of the fork's commits are queued, and clears them as the
// drain would.
func commitRecounts(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), `WITH gone AS (DELETE FROM contribution_dirty_sources WHERE repository_id = $1
		AND source_scope = 'commits' RETURNING full_history) SELECT count(*) FILTER (WHERE full_history) FROM gone`, forkRepoID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const privateParent = `{"full_name":"up/fork","default_branch":"main","private":true}`

// A private parent is read with the installation's own token: one it cannot read is stored by name with an
// empty branch, one it can read by its branch. A public parent needs no read of its own.
func TestPrivateForkParentReadability(t *testing.T) {
	for _, tc := range []struct {
		name, parent string
		status       int
		want         string
		parentReads  int
	}{
		{"public", `{"full_name":"up/fork","default_branch":"main"}`, 0, "up/fork@main", 0},
		{"private readable", privateParent, 0, "up/fork@main", 1},
		{"private 404", privateParent, http.StatusNotFound, "up/fork@", 1},
		{"private 403", privateParent, http.StatusForbidden, "up/fork@", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &forkGitHub{parent: tc.parent, parentStatus: tc.status}
			pool, gh := forkTestSetup(t, f)
			if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}); err != nil {
				t.Fatal(err)
			}
			if got := forkParent(t, pool); got != tc.want || f.read("/repos/up/fork") != tc.parentReads {
				t.Fatalf("parent = %q after %d parent reads, want %q after %d", got, f.read("/repos/up/fork"), tc.want, tc.parentReads)
			}
		})
	}
}

// Each change of the parent's readability counts the fork's commits again once, from their whole history; a sync
// that finds the same parent queues nothing.
func TestForkParentChangeRecountsCommitsOnce(t *testing.T) {
	f := &forkGitHub{parent: privateParent}
	pool, gh := forkTestSetup(t, f)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	step := func(status, want int) {
		t.Helper()
		f.set(func(f *forkGitHub) { f.parentStatus = status })
		if err := work(t, syncer); err != nil {
			t.Fatal(err)
		}
		if got := commitRecounts(t, pool); got != want {
			t.Fatalf("parent status %d (%s): recounts = %d, want %d", status, forkParent(t, pool), got, want)
		}
	}
	step(0, 1)                   // first resolution
	step(0, 0)                   // unchanged
	step(http.StatusNotFound, 1) // unreadable
	step(http.StatusNotFound, 0)
	step(0, 1) // readable again
	step(0, 0)
	step(http.StatusForbidden, 1)
}

// A fork with a stored parent keeps it when a lookup fails for any reason, and the sync goes on.
func TestResolvedForkKeepsParentWhenLookupFails(t *testing.T) {
	for _, failing := range []string{"fork", "parent"} {
		for _, status := range []int{http.StatusInternalServerError, http.StatusBadGateway, http.StatusUnavailableForLegalReasons, http.StatusTooManyRequests} {
			t.Run(failing+"/"+strconv.Itoa(status), func(t *testing.T) {
				f := &forkGitHub{parent: privateParent}
				pool, gh := forkTestSetup(t, f)
				syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
				if err := work(t, syncer); err != nil {
					t.Fatal(err)
				}
				commitRecounts(t, pool)
				f.set(func(f *forkGitHub) {
					if failing == "fork" {
						f.repoStatus = status
					} else {
						f.parentStatus = status
					}
				})
				if err := work(t, syncer); err != nil {
					t.Fatalf("sync after a failed lookup = %v, want nil", err)
				}
				if got := forkParent(t, pool); got != "up/fork@main" || commitRecounts(t, pool) != 0 {
					t.Fatalf("parent after a failed lookup = %q, want up/fork@main and no recount", got)
				}
			})
		}
	}
}

// After a rate limit the sync looks up no further parent; the forks keep the parents they have.
func TestRateLimitSkipsRemainingParentLookups(t *testing.T) {
	f := &forkGitHub{parent: `{"full_name":"up/fork","default_branch":"main"}`, other: true}
	pool, gh := forkTestSetup(t, f)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	before := f.read("/repos/acme/other")
	f.set(func(f *forkGitHub) { f.repoStatus = http.StatusTooManyRequests })
	if err := work(t, syncer); err != nil {
		t.Fatalf("sync after a rate limit = %v, want nil", err)
	}
	if got := f.read("/repos/acme/other"); got != before {
		t.Fatalf("acme/other was looked up %d more times after the rate limit", got-before)
	}
}

func TestForkParentIsResolvedAgainOnLaterSync(t *testing.T) {
	f := &forkGitHub{}
	pool, gh := forkTestSetup(t, f)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	parent := func() string { t.Helper(); return forkParent(t, pool) }
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	if got := parent(); got != "" {
		t.Fatalf("inaccessible parent = %q, want empty", got)
	}
	// A later sync picks up a parent that became visible, then a renamed parent branch.
	f.set(func(f *forkGitHub) { f.parent = `{"full_name":"up/fork","default_branch":"trunk"}` })
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	if got := parent(); got != "up/fork@trunk" {
		t.Fatalf("re-resolved parent = %q", got)
	}
	f.set(func(f *forkGitHub) { f.parent = `{"full_name":"up/fork","default_branch":"main"}` })
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	if got := parent(); got != "up/fork@main" {
		t.Fatalf("renamed parent branch = %q", got)
	}
}

func TestScopedForkCompareFailureKeepsCommits(t *testing.T) {
	f := &forkGitHub{parent: `{"full_name":"up/fork","default_branch":"main"}`}
	pool, gh := forkTestSetup(t, f)
	worker := testdb.Worker(t, pool)
	ctx := t.Context()
	if err := work(t, &sync.Worker{Pool: worker, GitHub: gh}); err != nil {
		t.Fatal(err)
	}
	ingester := &incremental.Worker{Pool: worker, GitHub: gh, Now: time.Now}
	job := &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}
	if err := contributions.MarkDirtySource(ctx, pool, instID, forkRepoID, "commits", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := ingester.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, pool); got != 101 {
		t.Fatalf("published fork commits = %d, want 101", got)
	}
	generation := scoringState(t, pool).Generation

	for _, status := range []int{http.StatusNotFound, http.StatusUnprocessableEntity} {
		f.set(func(f *forkGitHub) { f.secondPage = status })
		if err := contributions.MarkDirtySource(ctx, pool, instID, forkRepoID, "commits", time.Now().UTC(), false, false); err != nil {
			t.Fatal(err)
		}
		if err := ingester.Work(ctx, job); err != nil {
			t.Fatalf("compare %d: incremental = %v, want the source backed off", status, err)
		}
		if got := eventCount(t, pool); got != 101 {
			t.Fatalf("compare %d replaced the fork history with %d commits", status, got)
		}
		if state := scoringState(t, pool); state.Generation != generation || state.DeferredSources != 1 {
			t.Fatalf("compare %d published the source: %+v", status, state)
		}
	}
}

// A pull request's source keeps the fork's commits when the comparison of its commit refresh fails, publishes the pull
// request itself and leaves the commits to the repository's commits source.
func TestPullSourceForkCompareFailurePublishesThePull(t *testing.T) {
	f := &forkGitHub{parent: `{"full_name":"up/fork","default_branch":"main"}`}
	pool, gh := forkTestSetup(t, f)
	worker := testdb.Worker(t, pool)
	ctx := t.Context()
	if err := work(t, &sync.Worker{Pool: worker, GitHub: gh}); err != nil {
		t.Fatal(err)
	}
	ingester := &incremental.Worker{Pool: worker, GitHub: gh, Now: time.Now}
	job := &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}
	if err := contributions.MarkDirtySource(ctx, pool, instID, forkRepoID, "commits", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := ingester.Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	if got := eventCount(t, pool); got != 101 {
		t.Fatalf("published fork commits = %d, want 101", got)
	}
	f.set(func(f *forkGitHub) { f.secondPage = http.StatusNotFound })
	if err := contributions.MarkDirtySource(ctx, pool, instID, forkRepoID, "pull:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if err := ingester.Work(ctx, job); err != nil {
		t.Fatalf("incremental = %v, want the pull request published", err)
	}
	var commits, pulls int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE kind = 'commit'), count(*) FILTER (WHERE source_scope = 'pull:5')
		FROM contribution_events WHERE installation_id = $1`, instID).Scan(&commits, &pulls); err != nil {
		t.Fatal(err)
	}
	if commits != 101 || pulls != 2 {
		t.Fatalf("after a failed comparison: %d commits, %d pull request events, want 101 and 2", commits, pulls)
	}
	var sources []string
	rows, err := pool.Query(ctx, `SELECT source_scope FROM contribution_dirty_sources WHERE repository_id = $1 ORDER BY source_scope`, forkRepoID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var scope string
		if err := rows.Scan(&scope); err != nil {
			t.Fatal(err)
		}
		sources = append(sources, scope)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(sources, ",") != "commits" {
		t.Fatalf("open sources = %v, want only the commits source", sources)
	}
}

func TestUnresolvedForkFailsSyncWhenLookupFails(t *testing.T) {
	f := &forkGitHub{repoStatus: http.StatusBadGateway}
	pool, gh := forkTestSetup(t, f)
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}); err == nil {
		t.Fatal("sync with an unresolved fork and a failed lookup = nil, want the error")
	}
	if got := forkParent(t, pool); got != "<unresolved>" {
		t.Fatalf("parent after a failed first lookup = %q", got)
	}
}

func TestHiddenForkKeepsStoredParent(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			f := &forkGitHub{parent: `{"full_name":"up/fork","default_branch":"main"}`}
			pool, gh := forkTestSetup(t, f)
			syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
			if err := work(t, syncer); err != nil {
				t.Fatal(err)
			}
			f.set(func(f *forkGitHub) { f.repoStatus = status })
			if err := work(t, syncer); err != nil {
				t.Fatal(err)
			}
			if got := forkParent(t, pool); got != "up/fork@main" {
				t.Fatalf("parent after a %d lookup = %q, want up/fork@main", status, got)
			}
		})
	}
	// A fork never resolved stores no accessible parent, so its commits are listed from its own branch.
	f := &forkGitHub{repoStatus: http.StatusNotFound}
	pool, gh := forkTestSetup(t, f)
	if err := work(t, &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}); err != nil {
		t.Fatal(err)
	}
	if got := forkParent(t, pool); got != "" {
		t.Fatalf("parent of a hidden unresolved fork = %q, want empty", got)
	}
}

func TestUnchangedForkParentIsNotRewritten(t *testing.T) {
	f := &forkGitHub{parent: `{"full_name":"up/fork","default_branch":"main"}`}
	pool, gh := forkTestSetup(t, f)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	// Any later write to the parent columns fails the sync.
	if _, err := pool.Exec(t.Context(), `CREATE FUNCTION refuse_parent_write() RETURNS trigger LANGUAGE plpgsql AS
		$$BEGIN RAISE EXCEPTION 'parent rewritten'; END$$;
		CREATE TRIGGER refuse_parent_write BEFORE UPDATE OF parent_full_name, parent_default_branch ON repositories
		FOR EACH ROW EXECUTE FUNCTION refuse_parent_write()`); err != nil {
		t.Fatal(err)
	}
	if err := work(t, syncer); err != nil {
		t.Fatalf("sync with an unchanged parent = %v, want no parent write", err)
	}
}

// A fork seen for the first time stores its parent as the fork names it when only the private parent's read fails,
// and a later sync that can read the parent's answer replaces it.
func TestNewForkStoresNamedParentWhenParentReadFails(t *testing.T) {
	f := &forkGitHub{parent: privateParent, parentStatus: http.StatusBadGateway}
	pool, gh := forkTestSetup(t, f)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	if err := work(t, syncer); err != nil {
		t.Fatalf("first sync with a failed parent read = %v, want nil", err)
	}
	if got := forkParent(t, pool); got != "up/fork@main" {
		t.Fatalf("parent = %q, want up/fork@main", got)
	}
	f.set(func(f *forkGitHub) { f.parentStatus = http.StatusNotFound })
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	if got := forkParent(t, pool); got != "up/fork@" {
		t.Fatalf("parent after the parent answered 404 = %q, want up/fork@", got)
	}
}
