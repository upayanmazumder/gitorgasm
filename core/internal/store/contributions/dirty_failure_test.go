package contributions_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func (f fixture) fail(t *testing.T, d *contributions.DirtySource, quarantine bool) {
	t.Helper()
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		return contributions.FailDirtySource(t.Context(), tx, d, "internal_error", quarantine)
	}); err != nil {
		t.Fatal(err)
	}
}

// A failure recorded for an old revision neither delays nor quarantines a newer one.
func TestFailDirtySourceLeavesANewerRevisionEligible(t *testing.T) {
	for _, quarantine := range []bool{false, true} {
		f := newFixture(t)
		f.markAt(t, "issue:40", sourceTime)
		claimed := f.dirty(t, sourceTime.Add(time.Hour))
		f.markAt(t, "issue:40", sourceTime.Add(time.Minute))
		f.fail(t, claimed, quarantine)
		if f.runExists(t, claimed.Run.ID) {
			t.Fatal("the claimed run was not removed")
		}
		next := f.dirty(t, sourceTime.Add(2*time.Hour))
		if next == nil || next.SourceScope != "issue:40" || next.Revision != 2 {
			t.Fatalf("quarantine=%v: next claim = %+v, want revision 2", quarantine, next)
		}
	}
}

// A backed-off source is skipped until its retry time, while other sources are claimed.
func TestBackedOffDirtySourceWaitsForItsRetryTime(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	f.markAt(t, "issue:41", sourceTime)
	f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = now() - interval '1 day' WHERE source_scope = 'issue:40'`)
	claimed := f.dirty(t, sourceTime.Add(time.Hour))
	f.fail(t, claimed, false)
	if next := f.dirty(t, sourceTime.Add(2*time.Hour)); next == nil || next.SourceScope != "issue:41" {
		t.Fatalf("next claim = %+v, want issue:41", next)
	}
	var retry time.Time
	if err := f.pool.QueryRow(t.Context(), `SELECT retry_at FROM contribution_dirty_sources WHERE source_scope = 'issue:40'`).Scan(&retry); err != nil {
		t.Fatal(err)
	}
	var next *time.Time
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		next, err = contributions.NextDirtyRetry(t.Context(), tx, 11)
		return err
	}); err != nil || next == nil || !next.Equal(retry) {
		t.Fatalf("next retry = %v, %v; want %v", next, err, retry)
	}
}

// A retry that fell due after the drain's last claim is still reported, so a wake can be queued for it.
func TestNextDirtyRetryReportsADueRetry(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	claimed := f.dirty(t, sourceTime.Add(time.Hour))
	f.fail(t, claimed, false)
	f.exec(t, `UPDATE contribution_dirty_sources SET retry_at = now() - interval '1 second'`)
	var next *time.Time
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		next, err = contributions.NextDirtyRetry(t.Context(), tx, 11)
		return err
	}); err != nil || next == nil {
		t.Fatalf("next retry = %v, %v; want the due retry", next, err)
	}
}
