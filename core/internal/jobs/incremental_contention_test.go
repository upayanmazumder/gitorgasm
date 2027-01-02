package jobs_test

import (
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

// While a drain holds the installation lock, a contending job gives way to one waiting job instead of adding another.
func TestIncrementalContenderReusesTheWaitingJob(t *testing.T) {
	for _, tc := range []struct {
		name    string
		waiting string // scheduled_at of a waiting job, empty for none
		snooze  bool
	}{{"one waiting", "now() + interval '20 seconds'", false}, {"none waiting", "", true}, {"waiting past the retry", "now() + interval '1 hour'", true}} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFailureFixture(t)
			ctx := t.Context()
			holder, err := fx.pool.Acquire(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer holder.Release()
			if _, err := holder.Exec(ctx, `SELECT pg_advisory_lock(`+ingest.LockKey+`)`, instID); err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = holder.Exec(ctx, `SELECT pg_advisory_unlock(`+ingest.LockKey+`)`, instID) }()
			if tc.waiting != "" {
				if _, err := fx.pool.Exec(ctx, `INSERT INTO river_job (kind, queue, args, state, scheduled_at, max_attempts, attempt, attempted_at)
					VALUES ('ingest_incremental', 'github', jsonb_build_object('installation_id', $1::bigint), 'scheduled', `+tc.waiting+`, 8, 1, now())`, instID); err != nil {
					t.Fatal(err)
				}
			}
			ingester := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: time.Now}
			err = ingester.Work(ctx, &river.Job[queue.IngestIncremental]{
				JobRow: &rivertype.JobRow{ID: 1 << 40, Attempt: 1, MaxAttempts: 8}, Args: queue.IngestIncremental{InstallationID: instID}})
			_, snoozed := errors.AsType[*river.JobSnoozeError](err)
			if snoozed != tc.snooze || (!snoozed && err != nil) {
				t.Fatalf("contender = %v, want snooze %v", err, tc.snooze)
			}
		})
	}
}
