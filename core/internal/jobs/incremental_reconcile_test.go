package jobs_test

import (
	"errors"
	"fmt"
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

// A wake booked far ahead for one backed-off source does not stand in for the drain that another, claimable source needs now.
func TestReconcileQueuesADueDrainBehindAFarOffWake(t *testing.T) {
	fx := newFailureFixture(t)
	tw := rivertest.NewWorker(t, riverpgxv5.New(fx.worker), &river.Config{},
		&maintenance.ReconcileWorker{Pool: fx.worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, fx.pool))})
	exec := func(sql string) {
		t.Helper()
		if _, err := fx.pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	reconcile := func() {
		t.Helper()
		tx, err := fx.worker.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tw.Work(t.Context(), t, tx, queue.Reconcile{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	due := func() (n int) {
		t.Helper()
		if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_incremental'
			AND state IN ('available', 'scheduled', 'retryable') AND scheduled_at <= now()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	fx.markQueued(t)
	// issue:5 backed off for a day and booked its wake; the drain that held issue:8 was discarded on its last attempt.
	exec(`UPDATE contribution_dirty_sources SET retry_at = now() + interval '1 day' WHERE source_scope = 'issue:5'`)
	exec(`INSERT INTO river_job (kind, queue, args, state, scheduled_at, max_attempts)
		VALUES ('ingest_incremental', 'github', jsonb_build_object('installation_id', ` + fmt.Sprint(instID) + `::bigint), 'scheduled', now() + interval '1 day', 8)`)
	exec(`INSERT INTO river_job (kind, queue, args, state, attempt, attempted_at, finalized_at, max_attempts)
		VALUES ('ingest_incremental', 'github', jsonb_build_object('installation_id', ` + fmt.Sprint(instID) + `::bigint), 'discarded', 8, now(), now(), 8)`)
	reconcile()
	if got := due(); got != 1 {
		t.Fatalf("claimable source behind a wake a day away: %d due drains, want 1", got)
	}
}

// A drain that snoozes behind a pending full pass stays live, so each reconcile pass does not add another.
func TestReconcileCountsADrainSnoozedBehindAFullPass(t *testing.T) {
	fx := newFailureFixture(t)
	tw := rivertest.NewWorker(t, riverpgxv5.New(fx.worker), &river.Config{},
		&maintenance.ReconcileWorker{Pool: fx.worker, Maintenance: storemaintenance.NewSystem(testdb.System(t, fx.pool))})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := fx.pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	reconcile := func() {
		t.Helper()
		tx, err := fx.worker.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(t.Context()) }()
		if _, err := tw.Work(t.Context(), t, tx, queue.Reconcile{}, nil); err != nil {
			t.Fatal(err)
		}
	}
	fx.markQueued(t)
	exec(`INSERT INTO contribution_runs (installation_id, window_end, started_at, input_version) VALUES ($1, now(), now(), $2)`,
		instID, contributions.InputVersion)
	for i := 1; i <= 4; i++ {
		reconcile()
		var n int
		if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM river_job WHERE kind = 'ingest_incremental'
			AND state IN ('available', 'scheduled', 'retryable', 'running')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("reconcile %d while a full pass is pending: %d drains, want 1", i, n)
		}
		if _, ok := errors.AsType[*river.JobSnoozeError](fx.work(t)); !ok {
			t.Fatal("the drain did not snooze behind the pending full pass")
		}
		// River records the snooze as a scheduled job a minute ahead.
		exec(`UPDATE river_job SET state = 'scheduled', scheduled_at = now() + interval '1 minute' WHERE kind = 'ingest_incremental' AND state = 'available'`)
	}
}
