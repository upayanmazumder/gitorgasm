package jobs_test

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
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
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// failureFixture serves acme/web#8 as a healthy issue and lets each test answer acme/api#5.
type failureFixture struct {
	pool, worker *pgxpool.Pool
	gh           *github.Client
	healthyGets  atomic.Int32
	issue5Gets   atomic.Int32
	issue5       http.HandlerFunc            // issues/get for acme/api#5
	timeline5    http.HandlerFunc            // its timeline
	routes       map[string]http.HandlerFunc // other paths a test answers, checked first
	base         http.Handler                // the shared fake GitHub
}

func issueJSON(id, number int64, at time.Time) string {
	ts := at.UTC().Format(time.RFC3339)
	return fmt.Sprintf(`{"id":%d,"number":%d,"user":{"id":7,"login":"alice","type":"User"},"created_at":%q,"updated_at":%q,"state":"open"}`, id, number, ts, ts)
}

func newFailureFixture(t *testing.T) *failureFixture {
	t.Helper()
	fx := &failureFixture{}
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	fx.timeline5 = func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, `[]`) }
	f := &fakeGitHub{contributions: true}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.key = key
	base := f.handler(t)
	fx.base = base
	fx.routes = map[string]http.HandlerFunc{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if route, ok := fx.routes[r.URL.Path]; ok {
			route(w, r)
			return
		}
		switch r.URL.Path {
		case "/repos/acme/api/issues/5":
			fx.issue5Gets.Add(1)
			fx.issue5(w, r)
		case "/repos/acme/api/issues/5/timeline":
			fx.timeline5(w, r)
		case "/repos/acme/web/issues/8":
			fx.healthyGets.Add(1)
			_, _ = fmt.Fprint(w, issueJSON(8008, 8, at))
		case "/repos/acme/web/issues/8/timeline":
			_, _ = fmt.Fprint(w, `[]`)
		case "/repos/acme/api":
			_, _ = fmt.Fprintf(w, `{"id":%d,"name":"api","full_name":"acme/api","has_issues":true}`, apiRepoID)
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
	if _, err := fx.pool.Exec(t.Context(), `DELETE FROM river_job`); err != nil {
		t.Fatal(err)
	}
	return fx
}

// markQueued records issue:5 (older) and issue:8, as two webhooks would.
func (fx *failureFixture) markQueued(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	for _, s := range []struct {
		repo  int64
		scope string
		age   string
	}{{apiRepoID, "issue:5", "2 hours"}, {webRepoID, "issue:8", "1 hour"}} {
		if err := contributions.MarkDirtySource(ctx, fx.pool, instID, s.repo, s.scope, time.Now().UTC(), false, false); err != nil {
			t.Fatal(err)
		}
		if _, err := fx.pool.Exec(ctx, `UPDATE contribution_dirty_sources SET requested_at = now() - $1::interval WHERE source_scope = $2`, s.age, s.scope); err != nil {
			t.Fatal(err)
		}
	}
}

func (fx *failureFixture) work(t *testing.T) error {
	t.Helper()
	ingester := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: time.Now}
	return ingester.Work(t.Context(), &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}})
}

type sourceState struct {
	Attempts    int32
	Code        *string
	RetryAt     *time.Time
	Quarantined bool
	OpenRun     bool
}

func (fx *failureFixture) state(t *testing.T, scope string) *sourceState {
	t.Helper()
	var s sourceState
	err := fx.pool.QueryRow(t.Context(), `SELECT d.attempts, d.last_error_code, d.retry_at, d.quarantined_at IS NOT NULL,
		EXISTS (SELECT 1 FROM contribution_runs cr WHERE cr.installation_id = d.installation_id AND cr.source_scope = d.source_scope AND cr.completed_at IS NULL)
		FROM contribution_dirty_sources d WHERE d.installation_id = $1 AND d.source_scope = $2`, instID, scope).
		Scan(&s.Attempts, &s.Code, &s.RetryAt, &s.Quarantined, &s.OpenRun)
	if err != nil {
		return nil
	}
	return &s
}

func (fx *failureFixture) published(t *testing.T, scope string) bool {
	t.Helper()
	var n int
	if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE installation_id = $1 AND source_scope = $2`, instID, scope).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func (fx *failureFixture) queuedWakes(t *testing.T) []time.Time {
	t.Helper()
	rows, err := fx.pool.Query(t.Context(), `SELECT scheduled_at FROM river_job WHERE kind = 'ingest_incremental' AND state IN ('available', 'scheduled') ORDER BY scheduled_at`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(&at); err != nil {
			t.Fatal(err)
		}
		out = append(out, at)
	}
	return out
}

// A malformed object is quarantined for its revision; the rest of the queue drains in the same job.
func TestIncrementalDrainQuarantinesAMalformedSourceAndContinues(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"id":5005,"number":5,"state":"open"}`)
	}
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if !fx.published(t, "issue:8") || fx.healthyGets.Load() != 1 {
		t.Fatalf("healthy source was not published in the same job (reads %d)", fx.healthyGets.Load())
	}
	s := fx.state(t, "issue:5")
	if s == nil || !s.Quarantined || s.Attempts != 1 || s.Code == nil || *s.Code != "invalid_object" || s.RetryAt != nil || s.OpenRun {
		t.Fatalf("malformed source state = %+v, want quarantined after one attempt with no open run", s)
	}
	if err := fx.work(t); err != nil || fx.issue5Gets.Load() != 1 {
		t.Fatalf("quarantined source was read again: err=%v reads=%d", err, fx.issue5Gets.Load())
	}
	if wakes := fx.queuedWakes(t); len(wakes) != 0 {
		t.Fatalf("a quarantine-only queue scheduled wakes %v", wakes)
	}
	// A new delivery for the object clears the quarantine of the old revision.
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	if s := fx.state(t, "issue:5"); s == nil || s.Quarantined || s.Attempts != 0 || s.Code != nil {
		t.Fatalf("new revision state = %+v, want a clean failure state", s)
	}
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
	}
	if err := fx.work(t); err != nil || !fx.published(t, "issue:5") || fx.state(t, "issue:5") != nil {
		t.Fatalf("new revision did not publish: err=%v", err)
	}
}

// An inaccessible source backs off, the job finishes, and one wake is queued for its retry time.
func TestIncrementalDrainBacksOffAnInaccessibleSourceAndWakesForIt(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"message":"Resource not accessible by integration"}`)
	}
	fx.markQueued(t)
	if err := fx.work(t); err != nil {
		t.Fatalf("drain with an inaccessible source = %v, want it to finish", err)
	}
	if !fx.published(t, "issue:8") {
		t.Fatal("healthy source was not published")
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.Quarantined || s.Attempts != 1 || s.RetryAt == nil || s.OpenRun {
		t.Fatalf("inaccessible source state = %+v, want one attempt, a retry time and no open run", s)
	}
	if d := time.Until(*s.RetryAt); d < 30*time.Second || d > 90*time.Second {
		t.Fatalf("first retry in %s, want about one minute", d)
	}
	wakes := fx.queuedWakes(t)
	if len(wakes) != 1 || wakes[0].Sub(*s.RetryAt).Abs() > time.Second {
		t.Fatalf("wakes = %v, want one at %v", wakes, *s.RetryAt)
	}
	if err := fx.work(t); err != nil || fx.issue5Gets.Load() != 1 || len(fx.queuedWakes(t)) != 1 {
		t.Fatalf("a second drain read the backed-off source or queued another wake: err=%v reads=%d", err, fx.issue5Gets.Load())
	}
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET retry_at = now() - interval '1 second' WHERE source_scope = 'issue:5'`); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatal(err)
	}
	if s := fx.state(t, "issue:5"); s == nil || s.Attempts != 2 || s.RetryAt == nil || time.Until(*s.RetryAt) < 90*time.Second {
		t.Fatalf("second failure state = %+v, want a doubled backoff", s)
	}
}

// GitHub failing as a whole backs off the job and keeps the source's run, up to a bound.
func TestIncrementalTransientFailureKeepsTheRunThenBacksOffTheSource(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprint(w, `{"message":"Server Error"}`)
	}
	fx.markQueued(t)
	err := fx.work(t)
	if apiErr, ok := errors.AsType[*github.APIError](err); !ok || apiErr.Kind != github.KindTransient {
		t.Fatalf("drain = %v, want the transient error for River to retry", err)
	}
	if s := fx.state(t, "issue:5"); s == nil || s.Attempts != 1 || !s.OpenRun || s.RetryAt != nil || fx.healthyGets.Load() != 0 {
		t.Fatalf("after one transient failure: %+v, healthy reads %d", s, fx.healthyGets.Load())
	}
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET attempts = 7 WHERE source_scope = 'issue:5'`); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err != nil {
		t.Fatalf("drain after the bound = %v, want the source backed off and the queue drained", err)
	}
	s := fx.state(t, "issue:5")
	if s == nil || s.OpenRun || s.RetryAt == nil || !fx.published(t, "issue:8") {
		t.Fatalf("after the bound: %+v, healthy published %v", s, fx.published(t, "issue:8"))
	}
	if d := time.Until(*s.RetryAt); d < 30*time.Second || d > 90*time.Second {
		t.Fatalf("first backoff after kept attempts is %s, want about one minute", d)
	}
}

// A delivery that replaces a revision whose run is kept for resumption starts that revision's own run.
func TestIncrementalTransientFailureOfASupersededRevisionDoesNotHoldTheQueue(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprint(w, `{"message":"Server Error"}`)
	}
	fx.markQueued(t)
	if err := fx.work(t); err == nil {
		t.Fatal("first drain succeeded despite the transient failure")
	}
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	// The healthy source waits longest, so it is claimed once the superseded run is dropped.
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '3 hours' WHERE source_scope = 'issue:8'`); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err == nil {
		t.Fatal("the newer revision's transient failure must still back off the job")
	}
	if !fx.published(t, "issue:8") {
		t.Fatal("the healthy source waited behind the superseded revision")
	}
	var revision int64
	if err := fx.pool.QueryRow(t.Context(), `SELECT dirty_revision FROM contribution_runs WHERE source_scope = 'issue:5' AND completed_at IS NULL`).Scan(&revision); err != nil || revision != 2 {
		t.Fatalf("open run revision = %d, %v; want the newer revision's own run", revision, err)
	}
	if s := fx.state(t, "issue:5"); s == nil || s.Attempts != 1 {
		t.Fatalf("newer revision state = %+v, want one attempt", s)
	}
}

// A run that an earlier release skipped is not proof that its source is gone: the source is read again.
func TestIncrementalRevalidatesASkippedRunLeftByAnEarlierRelease(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{{"source still exists", http.StatusOK}, {"source answers 404", http.StatusNotFound}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
				if tc.status != http.StatusOK {
					w.WriteHeader(tc.status)
					_, _ = fmt.Fprint(w, `{"message":"Not Found"}`)
					return
				}
				_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
			}
			fx.markQueued(t)
			fx.publishedEvent(t, "kept", "issue:5")
			if err := store.WithWorker(t.Context(), fx.worker, instID, func(tx pgx.Tx) error {
				source, err := contributions.ClaimDirtySource(t.Context(), tx, instID, time.Now().UTC())
				if err != nil {
					return err
				}
				if _, err := contributions.ClaimRunRepository(t.Context(), tx, source.Run, source.RepositoryID); err != nil {
					return err
				}
				return contributions.SkipRunRepository(t.Context(), tx, source.Run.ID, source.RepositoryID)
			}); err != nil {
				t.Fatal(err)
			}
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			if fx.issue5Gets.Load() == 0 || !fx.published(t, "issue:8") {
				t.Fatalf("the skipped source was not read again (reads %d)", fx.issue5Gets.Load())
			}
			// A complete read replaces the source's events; an unproven 404 keeps them.
			if s := fx.state(t, "issue:5"); (tc.status == http.StatusOK) != (s == nil) || !fx.published(t, "issue:5") {
				t.Fatalf("source state = %+v, events kept %v", s, fx.hasEvent(t, "kept"))
			}
			if tc.status != http.StatusOK && !fx.hasEvent(t, "kept") {
				t.Fatal("a skipped run removed published events")
			}
		})
	}
}

// A missing timeline does not prove its issue is gone: the issue is read again before anything is removed.
func TestIncrementalNestedGoneChecksTheIssueItself(t *testing.T) {
	gone := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusGone)
		_, _ = fmt.Fprint(w, `{"message":"Gone"}`)
	}
	t.Run("issue still exists", func(t *testing.T) {
		fx := newFailureFixture(t)
		fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
		}
		fx.timeline5 = gone
		fx.markQueued(t)
		if _, err := fx.pool.Exec(t.Context(), `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
			VALUES ($1, $2, 'kept', 7, 'alice', 'issue_open', now() - interval '2 days', false, 'issue:5')`, instID, apiRepoID); err != nil {
			t.Fatal(err)
		}
		if err := fx.work(t); err != nil {
			t.Fatalf("drain = %v, want the source deferred", err)
		}
		if s := fx.state(t, "issue:5"); s == nil || s.RetryAt == nil || s.Quarantined || !fx.published(t, "issue:5") || !fx.published(t, "issue:8") {
			t.Fatalf("source state = %+v; its events must stay and the queue must drain", s)
		}
	})
	t.Run("issue is gone", func(t *testing.T) {
		fx := newFailureFixture(t)
		calls := 0
		fx.issue5 = func(w http.ResponseWriter, r *http.Request) {
			if calls++; calls == 1 {
				_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
				return
			}
			gone(w, r)
		}
		fx.timeline5 = gone
		fx.markQueued(t)
		fx.holdGone(t, "issue:5", "61 minutes")
		if err := fx.work(t); err != nil {
			t.Fatalf("drain = %v", err)
		}
		if s := fx.state(t, "issue:5"); s != nil || fx.published(t, "issue:5") || !fx.published(t, "issue:8") {
			t.Fatalf("a deleted issue must be published empty and acknowledged: %+v %v", s, fx.published(t, "issue:8"))
		}
	})
}

// Removing a deleted source's unpublished work, publishing it empty and acknowledging it commit together.
func TestIncrementalMissingSourceCleanupIsAtomic(t *testing.T) {
	fx := newFailureFixture(t)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusGone)
		_, _ = fmt.Fprint(w, `{"message":"This issue was deleted"}`)
	}
	fx.markQueued(t)
	fx.holdGone(t, "issue:5", "61 minutes")
	fx.publishedEvent(t, "deleted-issue-event", "issue:5")
	// The first write of a finished checkpoint fails once, as a lost connection would.
	if _, err := fx.pool.Exec(t.Context(), `CREATE SEQUENCE checkpoint_failures;
		CREATE FUNCTION fail_first_done() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF nextval('checkpoint_failures') = 1 THEN RAISE EXCEPTION 'connection lost'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER fail_first_done BEFORE UPDATE ON contribution_run_repositories
		FOR EACH ROW WHEN (NEW.phase = 'done') EXECUTE FUNCTION fail_first_done();
		GRANT USAGE ON SEQUENCE checkpoint_failures TO gitorgasm_worker`); err != nil {
		t.Fatal(err)
	}
	if err := fx.work(t); err == nil {
		t.Fatal("first drain succeeded despite the failed checkpoint write")
	}
	if s := fx.state(t, "issue:5"); s == nil || !fx.hasEvent(t, "deleted-issue-event") {
		t.Fatalf("a failed retirement left partial state: %+v", s)
	}
	if err := fx.work(t); err != nil {
		t.Fatalf("retry after the failed checkpoint write: %v", err)
	}
	if s := fx.state(t, "issue:5"); s != nil || fx.hasEvent(t, "deleted-issue-event") || !fx.published(t, "issue:8") {
		t.Fatalf("the deleted source must be published empty and acknowledged on retry: %+v %v", s, fx.published(t, "issue:8"))
	}
}

// publishedEvent stores an already published event of scope in acme/api.
func (fx *failureFixture) publishedEvent(t *testing.T, id, scope string) {
	t.Helper()
	if _, err := fx.pool.Exec(t.Context(), `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES ($1, $2, $3, 7, 'alice', CASE WHEN $4 LIKE 'comment:%' THEN 'comment' ELSE 'issue_open' END, now() - interval '2 days', false, $4)`,
		instID, apiRepoID, id, scope); err != nil {
		t.Fatal(err)
	}
}

func (fx *failureFixture) hasEvent(t *testing.T, id string) bool {
	t.Helper()
	var n int
	if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE installation_id = $1 AND event_id = $2`, instID, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// A finished run with nothing staged may come from an earlier release that read an unproven 404 as empty: the source is read again before publication.
func TestIncrementalRereadsAnEmptyFinishedRunBeforePublishing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
	}{{"source still exists", http.StatusOK}, {"source answers 404", http.StatusNotFound}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
				if tc.status != http.StatusOK {
					answer(tc.status, `{"message":"Not Found"}`)(w, nil)
					return
				}
				_, _ = fmt.Fprint(w, issueJSON(5005, 5, time.Now().Add(-time.Hour)))
			}
			fx.markQueued(t)
			fx.publishedEvent(t, "kept", "issue:5")
			if err := store.WithWorker(t.Context(), fx.worker, instID, func(tx pgx.Tx) error {
				source, err := contributions.ClaimDirtySource(t.Context(), tx, instID, time.Now().UTC())
				if err != nil {
					return err
				}
				if _, err := contributions.ClaimRunRepository(t.Context(), tx, source.Run, source.RepositoryID); err != nil {
					return err
				}
				return contributions.StageContributionPage(t.Context(), tx, source.Run.ID, source.RepositoryID,
					models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
			}); err != nil {
				t.Fatal(err)
			}
			if err := fx.work(t); err != nil {
				t.Fatalf("drain: %v", err)
			}
			if fx.issue5Gets.Load() == 0 || !fx.published(t, "issue:8") {
				t.Fatalf("the empty finished run was published without a read (reads %d)", fx.issue5Gets.Load())
			}
			if tc.status != http.StatusOK && !fx.hasEvent(t, "kept") {
				t.Fatal("an empty finished run removed published events")
			}
			if tc.status == http.StatusOK && !fx.hasEvent(t, "5005") && !fx.published(t, "issue:5") {
				t.Fatal("the source read again was not published")
			}
		})
	}
}
