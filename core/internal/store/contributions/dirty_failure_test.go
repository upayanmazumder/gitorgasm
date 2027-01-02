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
		_, err := contributions.FailDirtySource(t.Context(), tx, d, "internal_error", quarantine)
		return err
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

type failureState struct {
	Attempts    int32
	Code        *string
	RetryAt     *time.Time
	Quarantined bool
	First       time.Time
}

func (f fixture) failureState(t *testing.T, scope string) failureState {
	t.Helper()
	var s failureState
	if err := f.pool.QueryRow(t.Context(), `SELECT attempts, last_error_code, retry_at, quarantined_at IS NOT NULL, first_requested_at
		FROM contribution_dirty_sources WHERE installation_id = 11 AND repository_id = 101 AND source_scope = $1`, scope).
		Scan(&s.Attempts, &s.Code, &s.RetryAt, &s.Quarantined, &s.First); err != nil {
		t.Fatal(err)
	}
	return s
}

func (s failureState) clean() bool {
	return s.Attempts == 0 && s.Code == nil && s.RetryAt == nil && !s.Quarantined
}

// A new revision clears a quarantine even when an older release writes it, naming none of the failure columns.
func TestNewRevisionFromAnOlderWriterClearsTheQuarantine(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	f.fail(t, f.dirty(t, sourceTime.Add(time.Hour)), true)
	if s := f.failureState(t, "issue:40"); !s.Quarantined {
		t.Fatalf("state = %+v, want quarantined", s)
	}
	// The previous release's re-mark.
	f.exec(t, `INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time, is_deleted, full_history)
		VALUES (11, 101, 'issue:40', now(), false, false)
		ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = contribution_dirty_sources.revision + 1,
		requested_at = now(), event_time = GREATEST(contribution_dirty_sources.event_time, EXCLUDED.event_time)`)
	if s := f.failureState(t, "issue:40"); !s.clean() {
		t.Fatalf("state after a new revision = %+v, want clean", s)
	}
	if next := f.dirty(t, sourceTime.Add(2*time.Hour)); next == nil || next.Revision != 2 {
		t.Fatalf("next claim = %+v, want revision 2", next)
	}
}

// A row recreated with the claimed revision number after its run was removed is not blamed for the old claim.
func TestFailureOfAVanishedRunLeavesARecreatedRowClean(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	claimed := f.dirty(t, sourceTime.Add(time.Hour))
	// A transfer away removes the run and the row; the transfer back queues the object again at revision 1.
	f.exec(t, `DELETE FROM contribution_runs WHERE id = $1`, claimed.Run.ID)
	f.exec(t, `DELETE FROM contribution_dirty_sources WHERE source_scope = 'issue:40'`)
	f.markAt(t, "issue:40", sourceTime.Add(time.Minute))
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		if attempts, err := contributions.NoteDirtySourceAttempt(t.Context(), tx, claimed, "github_unavailable"); err != nil || attempts != 0 {
			t.Errorf("attempt of a vanished run counted: %d, %v", attempts, err)
		}
		if _, err := contributions.FailDirtySource(t.Context(), tx, claimed, "github_not_found", false); err != nil {
			return err
		}
		_, err := contributions.FailDirtySource(t.Context(), tx, claimed, "invalid_object", true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if s := f.failureState(t, "issue:40"); !s.clean() {
		t.Fatalf("recreated row state = %+v, want clean", s)
	}
}

// A reclassified pull keeps the issue's queue age, and a quarantined pull does not count as coverage.
func TestReclassifyCarriesQueueAgeAndRevivesAQuarantinedPull(t *testing.T) {
	hint := sourceTime.Add(time.Hour)
	t.Run("new pull source", func(t *testing.T) {
		f := newFixture(t)
		f.markAt(t, "issue:40", hint)
		f.exec(t, `UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '3 days' WHERE source_scope = 'issue:40'`)
		issue := f.failureState(t, "issue:40")
		if err := f.reclassify(t, f.dirty(t, hint.Add(2*time.Hour)), "pull:40"); err != nil {
			t.Fatal(err)
		}
		if pull := f.failureState(t, "pull:40"); !pull.First.Equal(issue.First) {
			t.Fatalf("pull first_requested_at = %v, want the issue's %v", pull.First, issue.First)
		}
	})
	t.Run("quarantined pull source", func(t *testing.T) {
		f := newFixture(t)
		f.markAt(t, "pull:40", hint)
		f.fail(t, f.dirty(t, hint.Add(time.Hour)), true)
		f.markAt(t, "issue:40", hint)
		claimed := f.dirty(t, hint.Add(2*time.Hour))
		if claimed == nil || claimed.SourceScope != "issue:40" {
			t.Fatalf("claimed %+v, want issue:40", claimed)
		}
		if err := f.reclassify(t, claimed, "pull:40"); err != nil {
			t.Fatal(err)
		}
		if f.dirtyRow(t, "issue:40") != nil {
			t.Fatal("issue source was not acknowledged")
		}
		if pull := f.failureState(t, "pull:40"); !pull.clean() {
			t.Fatalf("pull state = %+v, want a runnable revision", pull)
		}
		if next := f.dirty(t, hint.Add(3*time.Hour)); next == nil || next.SourceScope != "pull:40" {
			t.Fatalf("next claim = %+v, want pull:40", next)
		}
	})
}

// A pull row already covering the hint keeps its revision but takes the issue's older queue age, and never a younger one.
func TestReclassifyIntoACoveringPullKeepsTheOlderQueueAge(t *testing.T) {
	hint := sourceTime.Add(time.Hour)
	for _, tc := range []struct {
		name        string
		issueOlder  bool
		pullEventAt time.Time
	}{
		{"older issue, later pull", true, hint.Add(time.Minute)},
		{"older issue, same pull time", true, hint},
		{"older pull, later pull", false, hint.Add(time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.markAt(t, "issue:40", hint)
			f.markAt(t, "pull:40", tc.pullEventAt)
			f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = now() - interval '1 day',
				first_requested_at = now() - CASE WHEN (source_scope = 'issue:40') = $1 THEN interval '3 days' ELSE interval '1 day' END`, tc.issueOlder)
			issue, pull := f.failureState(t, "issue:40"), f.failureState(t, "pull:40")
			want := issue.First
			if !tc.issueOlder {
				want = pull.First
			}
			before := f.dirtyRow(t, "pull:40")
			// The claim goes by first request, so an older pull waits out this claim to let the issue be reclassified.
			f.exec(t, `UPDATE contribution_dirty_sources SET retry_at = now() + interval '1 hour' WHERE source_scope = 'pull:40'`)
			claimed := f.dirty(t, hint.Add(2*time.Hour))
			if claimed == nil || claimed.SourceScope != "issue:40" {
				t.Fatalf("claimed %+v, want issue:40", claimed)
			}
			f.exec(t, `UPDATE contribution_dirty_sources SET retry_at = NULL WHERE source_scope = 'pull:40'`)
			if err := f.reclassify(t, claimed, "pull:40"); err != nil {
				t.Fatal(err)
			}
			after := f.dirtyRow(t, "pull:40")
			if after == nil || after.Revision != before.Revision {
				t.Fatalf("pull row = %+v, want revision %d kept", after, before.Revision)
			}
			if got := f.failureState(t, "pull:40").First; !got.Equal(want) {
				t.Fatalf("pull first_requested_at = %v, want %v", got, want)
			}
		})
	}
}
