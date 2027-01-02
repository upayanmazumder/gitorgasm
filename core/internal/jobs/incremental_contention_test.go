package jobs_test

import (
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
			errs := make(chan error, 2)
			for i := range 2 {
				go func() {
					errs <- ingester.Work(ctx, &river.Job[queue.IngestIncremental]{
						JobRow: &rivertype.JobRow{ID: 1<<40 + int64(i), Attempt: 1, MaxAttempts: 8}, Args: queue.IngestIncremental{InstallationID: instID}})
				}()
			}
			for range 2 {
				if err := <-errs; err != nil {
					t.Errorf("contender = %v, want it to end", err)
				}
			}
			var queued, soon int
			if err := fx.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE scheduled_at <= now() + interval '30 seconds') FROM river_job
				WHERE kind = 'ingest_incremental' AND args @> jsonb_build_object('installation_id', $1::bigint)
				AND state IN ('available', 'scheduled', 'retryable')`, instID).Scan(&queued, &soon); err != nil {
				t.Fatal(err)
			}
			if queued != tc.queued || soon != 1 {
				t.Fatalf("queued %d drains, %d within the retry interval; want %d and 1", queued, soon, tc.queued)
			}
		})
	}
}
