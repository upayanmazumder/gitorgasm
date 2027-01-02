package jobs_test

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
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

// forkGitHub serves one fork, acme/fork, whose parent and second compare page can change.
type forkGitHub struct {
	mu         gosync.Mutex
	parent     string // full-repository parent JSON, or "" when the parent is not visible
	secondPage int    // status of the second compare page
	repoStatus int    // status of the fork's own repository read, or 0 to serve it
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
	mux.HandleFunc("GET /installation/repositories", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"total_count": 1, "repository_selection": "all", "repositories": []any{fork}})
	})
	mux.HandleFunc("GET /repos/acme/fork", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		parent, status := f.parent, f.repoStatus
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"failed"}`))
			return
		}
		body, _ := json.Marshal(fork)
		if parent != "" {
			body = []byte(strings.TrimSuffix(string(body), "}") + `,"parent":` + parent + `}`)
		}
		_, _ = w.Write(body)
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

func TestResolvedForkKeepsParentWhenLookupFails(t *testing.T) {
	f := &forkGitHub{parent: `{"full_name":"up/fork","default_branch":"main"}`}
	pool, gh := forkTestSetup(t, f)
	syncer := &sync.Worker{Pool: testdb.Worker(t, pool), GitHub: gh}
	if err := work(t, syncer); err != nil {
		t.Fatal(err)
	}
	f.set(func(f *forkGitHub) { f.repoStatus = http.StatusBadGateway })
	if err := work(t, syncer); err != nil {
		t.Fatalf("sync after a failed parent lookup = %v, want nil", err)
	}
	if got := forkParent(t, pool); got != "up/fork@main" {
		t.Fatalf("parent after a failed lookup = %q, want up/fork@main", got)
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
