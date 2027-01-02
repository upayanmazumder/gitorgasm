package jobs_test

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const apiRepoID, webRepoID = 100, 101 // acme/api and acme/web from the fake repository list

// reclassifyFixture serves acme/api#7 as a pull request through both issues/get and pulls/get,
// and acme/web#8 as an ordinary issue.
type reclassifyFixture struct {
	pool, worker         *pgxpool.Pool
	gh                   *github.Client
	issueGets, pullGets  atomic.Int32
	healthyGets          atomic.Int32
	onIssueGet           func(call int32) // runs while issues/get for #7 is in flight
	createdAt, updatedAt string
}

func newReclassifyFixture(t *testing.T) *reclassifyFixture {
	t.Helper()
	fx := &reclassifyFixture{}
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	fx.createdAt, fx.updatedAt = at.Format(time.RFC3339), at.Add(time.Minute).Format(time.RFC3339)
	f := &fakeGitHub{contributions: true}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.key = key
	base := f.handler(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/api/issues/7":
			call := fx.issueGets.Add(1)
			if fx.onIssueGet != nil {
				fx.onIssueGet(call)
			}
			_, _ = fmt.Fprintf(w, `{"id":7007,"number":7,"user":{"id":7,"login":"alice","type":"User"},"repository_url":"http://%s/repos/acme/api",`+
				`"pull_request":{"url":"http://%s/repos/acme/api/pulls/7"},"created_at":%q,"updated_at":%q,"state":"open"}`, r.Host, r.Host, fx.createdAt, fx.updatedAt)
		case "/repos/acme/api/pulls/7":
			fx.pullGets.Add(1)
			_, _ = fmt.Fprintf(w, `{"id":7070,"number":7,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"state":"open","base":{"repo":{"id":%d}}}`, fx.createdAt, fx.updatedAt, apiRepoID)
		case "/repos/acme/web/issues/8":
			fx.healthyGets.Add(1)
			_, _ = fmt.Fprintf(w, `{"id":8008,"number":8,"user":{"id":7,"login":"alice","type":"User"},"repository_url":"http://%s/repos/acme/web","created_at":%q,"updated_at":%q,"state":"open"}`, r.Host, fx.createdAt, fx.updatedAt)
		case "/repos/acme/api/pulls/7/reviews", "/repos/acme/api/issues/7/timeline", "/repos/acme/web/issues/8/timeline":
			_, _ = fmt.Fprint(w, `[]`)
		default:
			base.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	fx.gh = github.New(&config.GitHub{AppID: 42, PrivateKey: key, APIBaseURL: srv.URL, WebBaseURL: srv.URL, RequestTimeout: 5 * time.Second})
	fx.pool = testdb.New(t)
	fx.worker = testdb.Worker(t, fx.pool)
	seedStale(t, fx.pool)
	if err := work(t, &sync.Worker{Pool: fx.worker, GitHub: fx.gh}); err != nil {
		t.Fatal(err)
	}
	return fx
}

// mark records a dirty source whose hint and queue position are both age old.
func (fx *reclassifyFixture) mark(t *testing.T, repositoryID int64, scope string, age time.Duration) {
	t.Helper()
	fx.markHint(t, repositoryID, scope, age, age)
}

func (fx *reclassifyFixture) markHint(t *testing.T, repositoryID int64, scope string, hintAge, age time.Duration) {
	t.Helper()
	ctx := t.Context()
	if err := contributions.MarkDirtySource(ctx, fx.pool, instID, repositoryID, scope, time.Now().UTC().Add(-hintAge), false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET requested_at = now() - $1::interval
		WHERE installation_id = $2 AND repository_id = $3 AND source_scope = $4`, fmt.Sprintf("%d seconds", int(age.Seconds())), instID, repositoryID, scope); err != nil {
		t.Fatal(err)
	}
}

func (fx *reclassifyFixture) drain(t *testing.T) {
	t.Helper()
	ingester := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: time.Now}
	if err := ingester.Work(t.Context(), &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}); err != nil {
		t.Fatalf("incremental drain: %v", err)
	}
}

// assertDrained requires an empty queue, no open scoped run, and pull:7 plus issue:8 published.
func (fx *reclassifyFixture) assertDrained(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	var dirty, open int
	if err := fx.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM contribution_dirty_sources WHERE installation_id = $1),
		(SELECT count(*) FROM contribution_runs WHERE installation_id = $1 AND source_scope IS NOT NULL AND completed_at IS NULL)`, instID).Scan(&dirty, &open); err != nil {
		t.Fatal(err)
	}
	if dirty != 0 || open != 0 {
		t.Fatalf("dirty sources = %d and open scoped runs = %d, want none", dirty, open)
	}
	var scopes []string
	if err := fx.pool.QueryRow(ctx, `SELECT coalesce(array_agg(source_scope ORDER BY source_scope), '{}') FROM contribution_events
		WHERE installation_id = $1 AND source_scope IN ('pull:7', 'issue:7', 'issue:8')`, instID).Scan(&scopes); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(scopes) != "[issue:8 pull:7]" {
		t.Fatalf("published scopes = %v, want [issue:8 pull:7]", scopes)
	}
	if got := fx.pullGets.Load(); got != 1 {
		t.Fatalf("pulls/get calls = %d, want 1", got)
	}
	if got := fx.healthyGets.Load(); got != 1 {
		t.Fatalf("healthy issues/get calls = %d, want 1", got)
	}
}

// An issues webhook on a pull request used to queue issue:<n>; the drain must move it to pull:<n>
// and continue with the next source in the same job.
func TestIncrementalDrainReclassifiesAnIssueSourceThatIsAPullRequest(t *testing.T) {
	for _, tc := range []struct {
		name string
		pull time.Duration // age of a pending pull:7 hint, queued after issue:7; 0 means none is pending
	}{
		{"without a pending pull source", 0},
		{"with an older pending pull hint", 3 * time.Hour},
		{"with a newer pending pull hint", time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newReclassifyFixture(t)
			fx.mark(t, apiRepoID, "issue:7", 2*time.Hour)
			fx.mark(t, webRepoID, "issue:8", time.Hour)
			if tc.pull > 0 {
				fx.markHint(t, apiRepoID, "pull:7", tc.pull, time.Minute)
			}
			fx.drain(t)
			fx.assertDrained(t)
			if got := fx.issueGets.Load(); got != 1 {
				t.Fatalf("issues/get calls for the pull request = %d, want 1", got)
			}
		})
	}
}

func TestIncrementalDrainKeepsAnIssueRevisionThatArrivesDuringCollection(t *testing.T) {
	fx := newReclassifyFixture(t)
	fx.mark(t, apiRepoID, "issue:7", 2*time.Hour)
	fx.mark(t, webRepoID, "issue:8", time.Hour)
	fx.onIssueGet = func(call int32) {
		if call != 1 {
			return
		}
		// A webhook delivery for the same object lands while the claimed revision is being read.
		if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:7", time.Now().UTC(), false, false); err != nil {
			t.Error(err)
		}
	}
	fx.drain(t)
	fx.assertDrained(t)
	if got := fx.issueGets.Load(); got != 2 {
		t.Fatalf("issues/get calls = %d, want 2 (the newer revision is read again)", got)
	}
}

// A run opened for issue:<n> by an earlier release is resumed first, then reclassified.
func TestIncrementalDrainReclassifiesARunOpenedBeforeTheFix(t *testing.T) {
	fx := newReclassifyFixture(t)
	fx.mark(t, apiRepoID, "issue:7", 2*time.Hour)
	fx.mark(t, webRepoID, "issue:8", time.Hour)
	var runID int64
	if err := store.WithWorker(t.Context(), fx.worker, instID, func(tx pgx.Tx) error {
		source, err := contributions.ClaimDirtySource(t.Context(), tx, instID, time.Now().UTC())
		if err != nil {
			return err
		}
		if source == nil || source.SourceScope != "issue:7" {
			return fmt.Errorf("claim = %+v, want issue:7", source)
		}
		runID = source.Run.ID
		_, err = contributions.ClaimRunRepository(t.Context(), tx, source.Run, source.RepositoryID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	fx.drain(t)
	fx.assertDrained(t)
	var exists bool
	if err := fx.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM contribution_runs WHERE id = $1)`, runID).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists || fx.issueGets.Load() != 1 {
		t.Fatalf("earlier run kept = %v after %d issues/get calls, want it removed after one", exists, fx.issueGets.Load())
	}
}
