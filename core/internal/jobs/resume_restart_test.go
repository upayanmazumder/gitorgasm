package jobs_test

import (
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	storemaintenance "github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A coordinator that resumes a long block queues the next one hours ahead. A successful sync, or the
// reconcile that rebuilds a missing collection, must still start a pass at once: a sync that succeeds with
// the same token shows that the block has cleared.
func TestAQueuedResumeDoesNotHoldBackARestart(t *testing.T) {
	for _, via := range []string{"sync", "reconcile"} {
		t.Run(via, func(t *testing.T) {
			pool, gh := setup(t, &fakeGitHub{})
			seedStale(t, pool)
			seedSync(t, pool, instID, time.Hour, nil)
			worker := testdb.Worker(t, pool)
			coordinator := &ingest.Worker{Pool: worker, Now: time.Now}
			coordinate := func(blockedSince *time.Time) {
				t.Helper()
				err := coordinator.Work(t.Context(), &river.Job[queue.IngestContributions]{
					JobRow: &rivertype.JobRow{ID: 500}, Args: queue.IngestContributions{InstallationID: instID, BlockedSince: blockedSince}})
				var snooze *river.JobSnoozeError
				if err != nil && !errors.As(err, &snooze) {
					t.Fatal(err)
				}
			}
			exec := func(sql string, args ...any) {
				t.Helper()
				if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
					t.Fatal(err)
				}
			}
			// The first coordinator dispatches the repository, which then fails for the installation.
			coordinate(nil)
			exec(`UPDATE contribution_run_repositories SET dispatch_failed_at = now(), dispatch_not_before = now()
				WHERE dispatch_coordinator_id = 500`)
			exec(`DELETE FROM river_job WHERE kind IN ('ingest_repository', 'ingest_contributions')`)
			// The block has lasted 16 hours, so the next resume is queued six hours out.
			since := time.Now().Add(-16 * time.Hour)
			coordinate(&since)
			var resumeIn time.Duration
			if err := pool.QueryRow(t.Context(), `SELECT EXTRACT(EPOCH FROM min(scheduled_at) - now()) * interval '1 second'
				FROM river_job WHERE kind = 'ingest_contributions'`).Scan(&resumeIn); err != nil {
				t.Fatal(err)
			}
			if resumeIn < 5*time.Hour {
				t.Fatalf("resume queued in %s; want about six hours", resumeIn)
			}
			switch via {
			case "sync":
				if err := work(t, syncWorker(t, pool, gh)); err != nil {
					t.Fatal(err)
				}
			case "reconcile":
				tw := rivertest.NewWorker(t, riverpgxv5.New(worker), &river.Config{}, &maintenance.ReconcileWorker{Pool: worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, pool))})
				tx, err := worker.Begin(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if _, err := tw.Work(t.Context(), t, tx, queue.Reconcile{}, nil); err != nil {
					t.Fatal(err)
				}
				if err := tx.Commit(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			var due int
			if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_contributions'
				AND state IN ('available', 'scheduled', 'retryable') AND scheduled_at <= now() + interval '10 seconds'`).Scan(&due); err != nil {
				t.Fatal(err)
			}
			if due != 1 {
				t.Fatalf("passes due within seconds after the %s = %d; want 1", via, due)
			}
		})
	}
}
