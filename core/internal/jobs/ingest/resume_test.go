package ingest

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

// coordinate runs one full-pass coordinator attempt with the given job ID.
func (f repositoryFixture) coordinate(t *testing.T, coordinatorID int64) error {
	t.Helper()
	return (&Worker{Pool: f.worker, Now: time.Now}).Work(t.Context(), &river.Job[queue.IngestContributions]{
		JobRow: &rivertype.JobRow{ID: coordinatorID}, Args: queue.IngestContributions{InstallationID: 11}})
}

// queuedCoordinators reads the start times of queued full-pass coordinators.
func (f repositoryFixture) queuedCoordinators(t *testing.T) []time.Time {
	t.Helper()
	rows, err := f.owner.Query(t.Context(), `SELECT scheduled_at FROM river_job WHERE kind = 'ingest_contributions'
		AND state IN ('available', 'scheduled', 'retryable') ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var at []time.Time
	for rows.Next() {
		var next time.Time
		if err := rows.Scan(&next); err != nil {
			t.Fatal(err)
		}
		at = append(at, next)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return at
}

// A coordinator whose repositories all failed for the installation leaves them to another coordinator. It
// queues that coordinator for the end of their cooldown, so the pass goes on within minutes, not at the next sync.
func TestBlockedRepositoriesResumeWithTheNextCoordinator(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	tokenFails := repositoryTestGitHubTokens(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"A JSON web token could not be decoded"}`, http.StatusUnauthorized)
	}, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `[]`) })
	if err := f.runOnce(t, tokenFails, 500); err != nil {
		t.Fatal(err)
	}
	if _, blocked, _ := f.repositoryState(t); !blocked {
		t.Fatal("the token failure did not leave the repository to another coordinator")
	}
	before := time.Now()
	for range 2 {
		if err := f.coordinate(t, 500); err != nil {
			t.Fatal(err)
		}
	}
	queued := f.queuedCoordinators(t)
	if len(queued) != 1 || queued[0].Before(before) || queued[0].After(time.Now().Add(2*time.Minute)) {
		t.Fatalf("queued coordinators = %v; want one within minutes", queued)
	}
	// A failure that lasts, such as a refused token, holds the repository without its failure clock. The
	// wait grows with the run's age, so such a run queues a few coordinators a day, not one a minute.
	for _, c := range []struct {
		age, wait time.Duration
	}{{16 * time.Hour, 2 * time.Hour}, {5 * 24 * time.Hour, 6 * time.Hour}} {
		f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE kind = 'ingest_contributions'`)
		f.exec(t, `UPDATE contribution_runs SET window_end = now() - make_interval(secs => $2) WHERE id = $1`, f.run.ID, c.age.Seconds())
		before := time.Now()
		if err := f.coordinate(t, 500); err != nil {
			t.Fatal(err)
		}
		queued := f.queuedCoordinators(t)
		if len(queued) != 1 || queued[0].Before(before.Add(c.wait-time.Minute)) || queued[0].After(time.Now().Add(c.wait+time.Minute)) {
			t.Fatalf("run aged %s: queued coordinators = %v; want one in %s", c.age, queued, c.wait)
		}
	}
	// The next coordinator dispatches the repository again once its cooldown ends.
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now() WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	f.dispatch(t, 501)
	if got := f.currentlyDispatched(t); len(got) != 1 || got[0] != 30 {
		t.Fatalf("the next coordinator dispatched %v; want the blocked repository", got)
	}
	// A repository that keeps failing is skipped after the failure window, and the pass then completes.
	statusFails := repositoryTestGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"Validation Failed"}`, http.StatusUnprocessableEntity)
	})
	f.exec(t, `UPDATE contribution_run_repositories SET failure_started_at = now() - interval '61 minutes' WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	if err := f.runOnce(t, statusFails, 501); err != nil {
		t.Fatal(err)
	}
	if phase, _, _ := f.repositoryState(t); phase != "skipped" {
		t.Fatalf("phase after the failure window = %q; want skipped", phase)
	}
	if err := f.coordinate(t, 501); err != nil {
		t.Fatal(err)
	}
	var completed bool
	if err := f.owner.QueryRow(t.Context(), `SELECT completed_at IS NOT NULL FROM contribution_runs WHERE id = $1`, f.run.ID).Scan(&completed); err != nil || !completed {
		t.Fatalf("run completed = %t, %v", completed, err)
	}
	if got := f.queuedCoordinators(t); len(got) != 1 {
		t.Fatalf("queued coordinators after the pass = %v; want no new one", got)
	}
}
