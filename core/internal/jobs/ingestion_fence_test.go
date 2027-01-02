package jobs_test

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// fenceFixture has synced acme/api, acme/web and acme/infra, and serves acme/web#8 as a healthy issue source.
type fenceFixture struct {
	pool, worker *pgxpool.Pool
	f            *fakeGitHub
	gh           *github.Client
}

func newFenceFixture(t *testing.T) *fenceFixture {
	t.Helper()
	fx := &fenceFixture{f: &fakeGitHub{contributions: true}}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	fx.f.key = key
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	base := fx.f.handler(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/web/issues/8":
			_, _ = fmt.Fprint(w, issueJSON(8008, 8, at))
		case "/repos/acme/web/issues/8/timeline":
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
	if _, err := fx.pool.Exec(t.Context(), `DELETE FROM river_job`); err != nil {
		t.Fatal(err)
	}
	return fx
}

// markIssue8 records acme/web#8 as a webhook would, without queueing a job.
func (fx *fenceFixture) markIssue8(t *testing.T) {
	t.Helper()
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, webRepoID, "issue:8", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
}

// pauseScoped leaves the claimed source's run open, as an incremental job that snoozed mid-source does.
func (fx *fenceFixture) pauseScoped(t *testing.T) *contributions.DirtySource {
	t.Helper()
	var source *contributions.DirtySource
	if err := store.WithWorker(t.Context(), fx.worker, instID, func(tx pgx.Tx) error {
		var err error
		source, err = contributions.ClaimDirtySource(t.Context(), tx, instID, time.Now().UTC())
		return err
	}); err != nil || source == nil {
		t.Fatalf("claim: %+v, %v", source, err)
	}
	return source
}

func (fx *fenceFixture) coordinator(at time.Time) (*ingest.Worker, *ingest.RepositoryWorker) {
	now := func() time.Time { return at }
	return &ingest.Worker{Pool: fx.worker, Now: now}, &ingest.RepositoryWorker{Pool: fx.worker, GitHub: fx.gh, Now: now}
}

func (fx *fenceFixture) incremental(t *testing.T) error {
	t.Helper()
	w := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: time.Now}
	return w.Work(t.Context(), &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}})
}

func (fx *fenceFixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := fx.pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (fx *fenceFixture) runExists(t *testing.T, id int64) bool {
	t.Helper()
	return fx.count(t, `SELECT count(*) FROM contribution_runs WHERE id = $1`, id) == 1
}

func (fx *fenceFixture) openFullRuns(t *testing.T) int {
	t.Helper()
	return fx.count(t, `SELECT count(*) FROM contribution_runs WHERE installation_id = $1 AND source_scope IS NULL AND completed_at IS NULL`, instID)
}

func (fx *fenceFixture) revision(t *testing.T, scope string) int64 {
	t.Helper()
	var revision int64
	err := fx.pool.QueryRow(t.Context(), `SELECT revision FROM contribution_dirty_sources WHERE installation_id = $1 AND source_scope = $2`, instID, scope).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	return revision
}

func (fx *fenceFixture) issue8Published(t *testing.T) bool {
	t.Helper()
	return fx.count(t, `SELECT count(*) FROM contribution_events WHERE installation_id = $1 AND source_scope = 'issue:8'`, instID) > 0
}

func (fx *fenceFixture) queuedIncremental(t *testing.T) int {
	t.Helper()
	return fx.count(t, `SELECT count(*) FROM river_job WHERE kind = $1 AND state = 'available'`, queue.IngestIncremental{}.Kind())
}

func isSnooze(err error) bool {
	_, ok := errors.AsType[*river.JobSnoozeError](err)
	return ok
}

// A due full pass displaces a paused scoped attempt in its first cycle; the revision stays and drains after it.
func TestDueFullPassDisplacesAPausedScopedAttempt(t *testing.T) {
	fx := newFenceFixture(t)
	fx.markIssue8(t)
	paused := fx.pauseScoped(t)
	coordinator, collector := fx.coordinator(time.Now().UTC())

	job := &river.Job[queue.IngestContributions]{JobRow: &rivertype.JobRow{ID: 1}, Args: queue.IngestContributions{InstallationID: instID}}
	if err := coordinator.Work(t.Context(), job); err != nil && !isSnooze(err) {
		t.Fatal(err)
	}
	if fx.openFullRuns(t) != 1 || fx.runExists(t, paused.Run.ID) {
		t.Fatalf("full pass waited behind the scoped attempt: open full runs = %d, scoped run kept = %t",
			fx.openFullRuns(t), fx.runExists(t, paused.Run.ID))
	}
	if got := fx.revision(t, "issue:8"); got != paused.Revision {
		t.Fatalf("dirty revision = %d, want %d still pending", got, paused.Revision)
	}
	// Incremental work keeps deferring behind the valid full run.
	if err := fx.incremental(t); !isSnooze(err) || fx.revision(t, "issue:8") != paused.Revision {
		t.Fatalf("incremental job during the full pass: %v", err)
	}
	if err := drainRepositoryJobs(t, fx.pool, coordinator, collector, 1); err != nil {
		t.Fatalf("full pass: %v", err)
	}
	if fx.openFullRuns(t) != 0 {
		t.Fatal("full pass did not finish")
	}
	if fx.queuedIncremental(t) != 1 {
		t.Fatalf("queued incremental wakes after the full pass = %d, want 1", fx.queuedIncremental(t))
	}
	if err := fx.incremental(t); err != nil {
		t.Fatal(err)
	}
	if !fx.issue8Published(t) || fx.revision(t, "issue:8") != 0 {
		t.Fatal("the displaced source did not drain after the full pass")
	}
}

// A full job that is not due yet does nothing, so a paused scoped attempt keeps its progress and resumes.
func TestEarlyFullJobLeavesAPausedScopedAttempt(t *testing.T) {
	fx := newFenceFixture(t)
	ctx := t.Context()
	at := time.Now().UTC()
	if _, err := fx.pool.Exec(ctx, `INSERT INTO contribution_runs (installation_id, window_end, started_at, completed_at, input_version)
		VALUES ($1, $2, $2, $2, $3)`, instID, at.Add(-time.Hour), contributions.InputVersion); err != nil {
		t.Fatal(err)
	}
	fx.markIssue8(t)
	paused := fx.pauseScoped(t)
	coordinator, _ := fx.coordinator(at)
	job := &river.Job[queue.IngestContributions]{JobRow: &rivertype.JobRow{ID: 1}, Args: queue.IngestContributions{InstallationID: instID}}
	if err := coordinator.Work(ctx, job); err != nil {
		t.Fatalf("early full job = %v, want it to end", err)
	}
	if !fx.runExists(t, paused.Run.ID) || fx.openFullRuns(t) != 0 {
		t.Fatalf("early full job displaced the scoped attempt: kept = %t, open full runs = %d", fx.runExists(t, paused.Run.ID), fx.openFullRuns(t))
	}
	if err := fx.incremental(t); err != nil {
		t.Fatal(err)
	}
	if !fx.issue8Published(t) || fx.count(t, `SELECT count(*) FROM contribution_runs WHERE id = $1 AND completed_at IS NOT NULL`, paused.Run.ID) != 1 {
		t.Fatal("the paused scoped attempt did not finish")
	}
}

// A repository that fails the same way on every read through the failure window ends the run without full
// coverage, and incremental ingestion proceeds; only that repository's watermark stays behind.
func TestTerminalRepositoryFailureClosesTheFullRunIncomplete(t *testing.T) {
	fx := newFenceFixture(t)
	ctx := t.Context()
	fx.markIssue8(t)
	fx.f.setRepoStatus("infra", http.StatusUnprocessableEntity)
	coordinator, collector := fx.coordinator(time.Now().UTC())
	if err := drainRepositoryJobs(t, fx.pool, coordinator, collector, 1); !isSnooze(err) || fx.openFullRuns(t) != 1 {
		t.Fatalf("first 422: %v, want a retry in the open run", err)
	}
	ageRepositoryFailures(t, fx.pool)
	expireRepositoryDeferrals(t, fx.pool)
	if err := drainRepositoryJobs(t, fx.pool, coordinator, collector, 1); err != nil {
		t.Fatalf("full pass: %v", err)
	}
	if fx.openFullRuns(t) != 0 {
		t.Fatal("a failing repository held the full run open")
	}
	var phase string
	if err := fx.pool.QueryRow(ctx, `SELECT rr.phase FROM contribution_run_repositories rr JOIN repositories r ON r.github_id = rr.repository_id
		WHERE r.installation_id = $1 AND r.name = 'infra'`, instID).Scan(&phase); err != nil || phase != "skipped" {
		t.Fatalf("failed repository phase = %q, %v", phase, err)
	}
	watermarks := func(name string) int {
		return fx.count(t, `SELECT count(*) FROM repository_ingest_state s JOIN repositories r ON r.github_id = s.repository_id
			WHERE r.installation_id = $1 AND r.name = $2`, instID, name)
	}
	if watermarks("infra") != 0 || watermarks("api") != 1 || watermarks("web") != 1 {
		t.Fatalf("watermarks: infra %d, api %d, web %d", watermarks("infra"), watermarks("api"), watermarks("web"))
	}
	var code *string
	var version int
	var covered *time.Time
	if err := fx.pool.QueryRow(ctx, `SELECT last_error, input_version, last_ingested_at FROM scoring_state WHERE installation_id = $1`, instID).
		Scan(&code, &version, &covered); err != nil || code == nil || *code != "incomplete_repository_coverage" || version != 0 || covered != nil {
		t.Fatalf("coverage advanced: error = %v, input version = %d, covered = %v, %v", code, version, covered, err)
	}
	if fx.queuedIncremental(t) != 1 {
		t.Fatalf("queued incremental wakes after the full pass = %d, want 1", fx.queuedIncremental(t))
	}
	if err := fx.incremental(t); err != nil {
		t.Fatalf("incremental after the full pass: %v", err)
	}
	if !fx.issue8Published(t) {
		t.Fatal("incremental ingestion did not proceed")
	}
}

// A transient failure is not terminal: the run stays open for a retry and incremental work keeps waiting.
func TestTransientRepositoryFailureKeepsTheFullRunOpen(t *testing.T) {
	fx := newFenceFixture(t)
	fx.markIssue8(t)
	fx.f.setRepoStatus("infra", http.StatusBadGateway)
	coordinator, collector := fx.coordinator(time.Now().UTC())
	if err := drainRepositoryJobs(t, fx.pool, coordinator, collector, 1); !isSnooze(err) {
		t.Fatalf("full pass with a transient failure = %v, want a snooze", err)
	}
	if fx.openFullRuns(t) != 1 || fx.count(t, `SELECT count(*) FROM contribution_run_repositories WHERE phase = 'skipped'`) != 0 {
		t.Fatal("a transient failure closed the run or skipped the repository")
	}
	if err := fx.incremental(t); !isSnooze(err) || fx.issue8Published(t) {
		t.Fatalf("incremental job overtook the open full run: %v", err)
	}
}
