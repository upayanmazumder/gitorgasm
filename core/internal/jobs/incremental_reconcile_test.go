package jobs_test

import (
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	storemaintenance "github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A claimable source whose drain job was discarded gets a new one from the periodic reconciliation, once.
func TestReconcileQueuesADrainForAClaimableSourceWithoutAJob(t *testing.T) {
	fx := newFailureFixture(t)
	tw := rivertest.NewWorker(t, riverpgxv5.New(fx.worker), &river.Config{},
		&maintenance.ReconcileWorker{Pool: fx.worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, fx.pool))})
	reconcile := func() (n int) {
		t.Helper()
		tx, err := fx.worker.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tw.Work(t.Context(), t, tx, queue.Reconcile{}, nil); err != nil {
			t.Fatal(err)
		}
		if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_incremental' AND state <> 'discarded'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := fx.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", time.Now().UTC(), false, false); err != nil {
		t.Fatal(err)
	}
	// Backed-off and quarantined sources are not claimable and wait for their own wake.
	exec(`UPDATE contribution_dirty_sources SET retry_at = now() + interval '1 hour'`)
	if got := reconcile(); got != 0 {
		t.Fatalf("backed-off source: %d drains, want 0", got)
	}
	exec(`UPDATE contribution_dirty_sources SET retry_at = NULL, quarantined_at = now(), last_error_code = 'invalid_object'`)
	if got := reconcile(); got != 0 {
		t.Fatalf("quarantined source: %d drains, want 0", got)
	}
	exec(`UPDATE contribution_dirty_sources SET quarantined_at = NULL, retry_at = now() - interval '1 second'`)
	if got := reconcile(); got != 1 {
		t.Fatalf("claimable source without a job: %d drains, want 1", got)
	}
	if got := reconcile(); got != 1 {
		t.Fatalf("claimable source with a queued job: %d drains, want 1", got)
	}
	exec(`UPDATE river_job SET state = 'running', attempt = 1, attempted_at = now() WHERE kind = 'ingest_incremental'`)
	if got := reconcile(); got != 1 {
		t.Fatalf("claimable source with a running job: %d drains, want 1", got)
	}
	// River discarded the job on its last attempt before the continuation committed.
	exec(`UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE kind = 'ingest_incremental'`)
	if got := reconcile(); got != 1 {
		t.Fatalf("claimable source after a discard: %d drains, want 1", got)
	}
}
