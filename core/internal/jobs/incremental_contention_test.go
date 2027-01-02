package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

// While a drain holds the installation lock, contenders that start together end and leave one drain queued within
// the retry interval: the waiting job if there is one, or a single new one.
func TestIncrementalContendersLeaveOneRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		waiting string // scheduled_at of a waiting job, empty for none
		queued  int    // incremental jobs queued afterwards, the far-off wake included
	}{{"one waiting", "now() + interval '20 seconds'", 1}, {"none waiting", "", 1}, {"waiting past the retry", "now() + interval '1 hour'", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			fx, ingester := newContention(t, tc.waiting)
			ids := []int64{fx.runningDrain(t), fx.runningDrain(t)}
			errs := make(chan error, len(ids))
			for _, id := range ids {
				go func() { errs <- contend(t, ingester, id) }()
			}
			for range ids {
				if err := <-errs; err != nil {
					t.Errorf("contender = %v, want it to end", err)
				}
			}
			if queued, soon := fx.queuedDrains(t); queued != tc.queued || soon != 1 {
				t.Fatalf("queued %d drains, %d within the retry interval; want %d and 1", queued, soon, tc.queued)
			}
		})
	}
}

// A contender that runs alone snoozes instead of finishing one job and queuing the next every retry interval,
// unless a queued drain starts within that interval.
func TestIncrementalLoneContenderSnoozesWhileTheLockIsHeld(t *testing.T) {
	for _, tc := range []struct {
		name    string
		waiting string
		snooze  bool
		queued  int
	}{{"one waiting", "now() + interval '20 seconds'", false, 1}, {"none waiting", "", true, 0}, {"waiting past the retry", "now() + interval '1 hour'", true, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			fx, ingester := newContention(t, tc.waiting)
			err := contend(t, ingester, fx.runningDrain(t))
			if _, snoozed := errors.AsType[*river.JobSnoozeError](err); snoozed != tc.snooze || (!snoozed && err != nil) {
				t.Fatalf("contender = %v, want snooze %v", err, tc.snooze)
			}
			if queued, _ := fx.queuedDrains(t); queued != tc.queued {
				t.Fatalf("queued %d drains, want %d", queued, tc.queued)
			}
		})
	}
}

// newContention holds the installation lock for the test and queues a waiting drain at waiting, if set.
func newContention(t *testing.T, waiting string) (*failureFixture, *incremental.Worker) {
	t.Helper()
	fx := newFailureFixture(t)
	ctx := t.Context()
	holder, err := fx.pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(holder.Release)
	if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(`+ingest.LockKey+`)`, instID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = holder.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(`+ingest.LockKey+`)`, instID)
	})
	if waiting != "" {
		if _, err := fx.pool.Exec(ctx, `INSERT INTO river_job (kind, queue, args, state, scheduled_at, max_attempts, attempt, attempted_at)
			VALUES ('ingest_incremental', 'github', jsonb_build_object('installation_id', $1::bigint), 'scheduled', `+waiting+`, 8, 1, now())`, instID); err != nil {
			t.Fatal(err)
		}
	}
	return fx, &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: time.Now}
}

// runningDrain records a drain of the installation that River has started, as it does before Work runs.
func (fx *failureFixture) runningDrain(t *testing.T) int64 {
	t.Helper()
	var id int64
	if err := fx.pool.QueryRow(t.Context(), `INSERT INTO river_job (kind, queue, args, state, max_attempts, attempt, attempted_at)
		VALUES ('ingest_incremental', 'github', jsonb_build_object('installation_id', $1::bigint), 'running', 8, 1, now()) RETURNING id`, instID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func contend(t *testing.T, ingester *incremental.Worker, id int64) error {
	t.Helper()
	return ingester.Work(t.Context(), &river.Job[queue.IngestIncremental]{
		JobRow: &rivertype.JobRow{ID: id, Attempt: 1, MaxAttempts: 8}, Args: queue.IngestIncremental{InstallationID: instID}})
}

// queuedDrains counts the installation's queued drains, and those that start within the retry interval.
func (fx *failureFixture) queuedDrains(t *testing.T) (queued, soon int) {
	t.Helper()
	if err := fx.pool.QueryRow(t.Context(), `SELECT count(*), count(*) FILTER (WHERE scheduled_at <= now() + interval '30 seconds') FROM river_job
		WHERE kind = 'ingest_incremental' AND args @> jsonb_build_object('installation_id', $1::bigint)
		AND state IN ('available', 'scheduled', 'retryable')`, instID).Scan(&queued, &soon); err != nil {
		t.Fatal(err)
	}
	return queued, soon
}
