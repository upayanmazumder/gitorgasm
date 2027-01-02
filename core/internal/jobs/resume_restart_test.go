package jobs_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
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
			// The new pass resumes the run, so the resume coordinator queued ahead is cancelled.
			var ahead int
			if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_contributions'
				AND state IN ('available', 'scheduled', 'retryable') AND scheduled_at > now() + interval '1 minute'`).Scan(&ahead); err != nil {
				t.Fatal(err)
			}
			if ahead != 0 {
				t.Fatalf("passes queued ahead after the %s = %d; want the resume cancelled", via, ahead)
			}
		})
	}
}

// A sync during an open run joins the run's coordinator, which River leaves scheduled a few seconds ahead
// between dispatch rounds, whether or not it resumed a block. Repeated syncs within the collection gap join
// the pass the first one held.
func TestRepeatedSyncsQueueOneFullPass(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, pool *pgxpool.Pool)
	}{
		{"open run, snoozed coordinator", func(t *testing.T, pool *pgxpool.Pool) {
			t.Helper()
			snoozedCoordinator(t, pool, `jsonb_build_object('installation_id', $2::bigint)`)
		}},
		{"open run, snoozed resume coordinator", func(t *testing.T, pool *pgxpool.Pool) {
			t.Helper()
			snoozedCoordinator(t, pool, `jsonb_build_object('installation_id', $2::bigint, 'blocked_since', now() - interval '16 hours')`)
		}},
		{"within the collection gap", func(t *testing.T, pool *pgxpool.Pool) {
			t.Helper()
			seedCollection(t, pool, instID, 4*time.Hour, contributions.InputVersion)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, gh := setup(t, &fakeGitHub{})
			seedStale(t, pool)
			seedSync(t, pool, instID, time.Hour, nil)
			tc.setup(t, pool)
			for range 3 {
				if err := work(t, syncWorker(t, pool, gh)); err != nil {
					t.Fatal(err)
				}
			}
			var n int
			if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_contributions'
				AND state IN ('available', 'scheduled', 'retryable')`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n != 1 {
				t.Fatalf("full passes queued after three syncs = %d; want 1", n)
			}
		})
	}
}

// snoozedCoordinator opens a run with a first coordinator and leaves it as River does between dispatch rounds:
// scheduled a few seconds ahead after an attempt, with the given args.
func snoozedCoordinator(t *testing.T, pool *pgxpool.Pool, args string) {
	t.Helper()
	coordinator := &ingest.Worker{Pool: testdb.Worker(t, pool), Now: time.Now}
	err := coordinator.Work(t.Context(), &river.Job[queue.IngestContributions]{
		JobRow: &rivertype.JobRow{ID: 500}, Args: queue.IngestContributions{InstallationID: instID}})
	var snooze *river.JobSnoozeError
	if err != nil && !errors.As(err, &snooze) {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `DELETE FROM river_job WHERE kind = 'ingest_contributions'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO river_job (kind, queue, args, state, scheduled_at, attempted_at, max_attempts, attempt, priority)
		VALUES ('ingest_contributions', $1, `+args+`, 'scheduled', now() + interval '30 seconds', now(), 9, 1, 1)`, queue.GitHub, instID); err != nil {
		t.Fatal(err)
	}
}

// A pass held to the end of the collection gap does not absorb a rebuild that is due now, such as after a
// release changes the input version.
func TestAHeldPassDoesNotDelayARebuild(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	seedSync(t, pool, instID, time.Hour, nil)
	seedCollection(t, pool, instID, 4*time.Hour, contributions.InputVersion)
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatal(err)
	}
	// A deploy bumps the input version: the last collection must be rebuilt at once.
	if _, err := pool.Exec(t.Context(), `UPDATE contribution_runs SET input_version = $1`, contributions.InputVersion-1); err != nil {
		t.Fatal(err)
	}
	worker := testdb.Worker(t, pool)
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
	var due int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_contributions'
		AND state IN ('available', 'scheduled', 'retryable') AND scheduled_at <= now() + interval '10 seconds'`).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if due != 1 {
		t.Fatalf("rebuild passes due now = %d; want 1", due)
	}
}

// A sync that succeeds while a resume coordinator is snoozed between its rounds joins it, and the coordinator
// then counts its block from the sync: it resumes within minutes instead of backing off for hours.
func TestASyncResetsTheBackoffOfTheResumeItJoins(t *testing.T) {
	pool, gh := setup(t, &fakeGitHub{})
	seedStale(t, pool)
	seedSync(t, pool, instID, time.Hour, nil)
	coordinator := &ingest.Worker{Pool: testdb.Worker(t, pool), Now: time.Now}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	coordinate := func(id int64, args queue.IngestContributions) {
		t.Helper()
		err := coordinator.Work(t.Context(), &river.Job[queue.IngestContributions]{JobRow: &rivertype.JobRow{ID: id}, Args: args})
		var snooze *river.JobSnoozeError
		if err != nil && !errors.As(err, &snooze) {
			t.Fatal(err)
		}
	}
	// A first sync records the repositories, then the resume coordinator 501 dispatches them again, they fail
	// for the installation, and River leaves the coordinator snoozed between rounds.
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatal(err)
	}
	exec(`DELETE FROM river_job WHERE kind IN ('ingest_repository', 'ingest_contributions')`)
	since := time.Now().Add(-16 * time.Hour).UTC().Round(time.Second)
	coordinate(501, queue.IngestContributions{InstallationID: instID, BlockedSince: &since})
	exec(`UPDATE contribution_run_repositories SET dispatch_failed_at = now(), dispatch_not_before = now()
		WHERE dispatch_coordinator_id = 501`)
	exec(`DELETE FROM river_job WHERE kind IN ('ingest_repository', 'ingest_contributions')`)
	exec(`INSERT INTO river_job (id, kind, queue, args, state, scheduled_at, attempted_at, max_attempts, attempt, priority)
		VALUES (501, 'ingest_contributions', $1, jsonb_build_object('installation_id', $2::bigint, 'blocked_since', $3::timestamptz),
		'scheduled', now() + interval '2 seconds', now(), 9, 1, 1)`, queue.GitHub, instID, since)
	if err := work(t, syncWorker(t, pool, gh)); err != nil {
		t.Fatal(err)
	}
	// River runs the coordinator with the args stored now.
	var encoded []byte
	if err := pool.QueryRow(t.Context(), `SELECT args FROM river_job WHERE id = 501`).Scan(&encoded); err != nil {
		t.Fatal(err)
	}
	var args queue.IngestContributions
	if err := json.Unmarshal(encoded, &args); err != nil {
		t.Fatal(err)
	}
	// It dispatches a repository the sync added; the repositories it dispatched have all failed again by its
	// next round.
	exec(`DELETE FROM river_job WHERE kind IN ('ingest_repository', 'ingest_contributions')`)
	coordinate(501, args)
	exec(`UPDATE contribution_run_repositories SET dispatch_coordinator_id = 501, dispatch_failed_at = now(), dispatch_not_before = now()
		WHERE phase NOT IN ('done', 'skipped')`)
	exec(`DELETE FROM river_job WHERE kind IN ('ingest_repository', 'ingest_contributions')`)
	coordinate(501, args)
	var due int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_contributions'
		AND state IN ('available', 'scheduled', 'retryable') AND scheduled_at <= now() + interval '2 minutes'`).Scan(&due); err != nil {
		t.Fatal(err)
	}
	if due != 1 {
		t.Fatalf("passes due within minutes after the sync = %d; want 1", due)
	}
}
