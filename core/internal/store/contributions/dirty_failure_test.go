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
		next, err = contributions.NextDirtyRetry(t.Context(), tx, 11, sourceTime.Add(2*time.Hour))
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
		next, err = contributions.NextDirtyRetry(t.Context(), tx, 11, sourceTime.Add(2*time.Hour))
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

// A hint at or after the claim time waits for a later window; other sources are claimed meanwhile.
func TestDirtySourceHintAheadOfTheClockWaitsForALaterWindow(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime.Add(5*time.Second))
	f.markAt(t, "issue:41", sourceTime.Add(-time.Hour))
	f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = now() - interval '1 day' WHERE source_scope = 'issue:40'`)
	if claimed := f.dirty(t, sourceTime); claimed == nil || claimed.SourceScope != "issue:41" {
		t.Fatalf("claim = %+v, want issue:41 while issue:40 is ahead of the window", claimed)
	}
	f.exec(t, `DELETE FROM contribution_runs`)
	f.exec(t, `DELETE FROM contribution_dirty_sources WHERE source_scope = 'issue:41'`)
	if claimed := f.dirty(t, sourceTime.Add(5*time.Second)); claimed != nil {
		t.Fatalf("claim at the hint time = %+v, want none: the window end is exclusive", claimed)
	}
	var next *time.Time
	var dbNow time.Time
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `SELECT now()`).Scan(&dbNow); err != nil {
			return err
		}
		var err error
		next, err = contributions.NextDirtyRetry(t.Context(), tx, 11, sourceTime)
		return err
	}); err != nil || next == nil {
		t.Fatalf("next wake = %v, %v; want one for the waiting hint", next, err)
	}
	if want := dbNow.Add(6 * time.Second); !next.Equal(want) {
		t.Fatalf("wake = %v, want %v", next, want)
	}
	if claimed := f.dirty(t, sourceTime.Add(6*time.Second)); claimed == nil || claimed.SourceScope != "issue:40" || !claimed.Run.WindowEnd.After(sourceTime.Add(5*time.Second)) {
		t.Fatalf("later claim = %+v, want issue:40 with a window that covers its hint", claimed)
	}
}

// A hint far ahead of every clock is capped when written and, when an earlier release stored it uncapped,
// claimed at once instead of waiting for a window that never comes. A backed-off source keeps its retry wake.
func TestFarFutureHintDoesNotHoldItsSourceBack(t *testing.T) {
	f := newFixture(t)
	future := time.Now().Add(100 * 365 * 24 * time.Hour)
	f.markAt(t, "issue:40", future)
	var capped bool
	if err := f.pool.QueryRow(t.Context(), `SELECT event_time <= now() + interval '5 minutes' FROM contribution_dirty_sources
		WHERE source_scope = 'issue:40'`).Scan(&capped); err != nil || !capped {
		t.Fatalf("stored hint capped = %t, %v; want at most five minutes past the database clock", capped, err)
	}
	// An earlier release stored hints as sent.
	f.exec(t, `UPDATE contribution_dirty_sources SET event_time = now() + interval '100 years' WHERE source_scope = 'issue:40'`)
	claimed := f.dirty(t, time.Now())
	if claimed == nil || claimed.SourceScope != "issue:40" || claimed.HintLead < contributions.UncappedHintLead {
		t.Fatalf("claim = %+v, want issue:40 claimed now with its lead reported", claimed)
	}
	f.fail(t, claimed, false)
	var retry time.Time
	if err := f.pool.QueryRow(t.Context(), `SELECT retry_at FROM contribution_dirty_sources WHERE source_scope = 'issue:40'`).Scan(&retry); err != nil {
		t.Fatal(err)
	}
	var next *time.Time
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		next, err = contributions.NextDirtyRetry(t.Context(), tx, 11, time.Now())
		return err
	}); err != nil || next == nil || !next.Equal(retry) {
		t.Fatalf("next wake = %v, %v; want the retry at %v, not the far hint", next, err, retry)
	}
	// A later delivery caps the stored hint too, so a newer hint and its deletion flag are not ignored behind it.
	f.markAt(t, "issue:40", time.Now())
	if err := f.pool.QueryRow(t.Context(), `SELECT event_time <= now() + interval '5 minutes' FROM contribution_dirty_sources
		WHERE source_scope = 'issue:40'`).Scan(&capped); err != nil || !capped {
		t.Fatalf("merged hint capped = %t, %v", capped, err)
	}
}

// A source that stays missing, of unverified ownership or moved out of sight is read weekly; other failures stay daily.
func TestLastingMissingSourceBacksOffWeekly(t *testing.T) {
	for code, want := range map[string]time.Duration{
		"github_not_found": 7 * 24 * time.Hour, "comment_parent_unverified": 7 * 24 * time.Hour,
		"issue_repository_unverified": 7 * 24 * time.Hour, "issues_disabled": 7 * 24 * time.Hour, "internal_error": 24 * time.Hour,
		"unverified_redirect": 7 * 24 * time.Hour, "redirect_target_unavailable": 7 * 24 * time.Hour,
		"moved_outside_installation": 7 * 24 * time.Hour, "repository_reassigned": 24 * time.Hour,
	} {
		f := newFixture(t)
		f.markAt(t, "issue:40", sourceTime)
		for attempts, wantAt := range map[int]time.Duration{14: 24 * time.Hour, 15: want} {
			f.exec(t, `UPDATE contribution_dirty_sources SET attempts = $1, retry_at = NULL, last_error_code = $2`, attempts-1, code)
			claimed := f.dirty(t, sourceTime.Add(time.Duration(attempts)*time.Hour))
			if claimed == nil {
				t.Fatalf("%s: nothing to claim at attempt %d", code, attempts)
			}
			if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
				_, err := contributions.FailDirtySource(t.Context(), tx, claimed, code, false)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			var wait time.Duration
			if err := f.pool.QueryRow(t.Context(), `SELECT extract(epoch FROM retry_at - last_attempt_at)::bigint * 1000000000
				FROM contribution_dirty_sources WHERE source_scope = 'issue:40'`).Scan(&wait); err != nil {
				t.Fatal(err)
			}
			if wait != wantAt {
				t.Fatalf("%s after %d failures waits %v, want %v", code, attempts, wait, wantAt)
			}
		}
	}
}

// Publication retires an issue only after two not-found answers. Earlier failures of another kind do not count
// toward them: the first not-found answer starts the count again and is read again within a minute.
func TestFirstNotFoundAnswerStartsTheCountAgain(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	state := func() (attempts int, wait time.Duration) {
		t.Helper()
		if err := f.pool.QueryRow(t.Context(), `SELECT attempts, extract(epoch FROM retry_at - last_attempt_at)::bigint * 1000000000
			FROM contribution_dirty_sources WHERE source_scope = 'issue:40'`).Scan(&attempts, &wait); err != nil {
			t.Fatal(err)
		}
		return attempts, wait
	}
	for i, code := range []string{"github_server_error", "internal_error", "github_not_found", "github_not_found"} {
		f.exec(t, `UPDATE contribution_dirty_sources SET retry_at = NULL`)
		claimed := f.dirty(t, sourceTime.Add(time.Duration(i+1)*time.Hour))
		if claimed == nil {
			t.Fatalf("nothing to claim before failure %d", i+1)
		}
		if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
			_, err := contributions.FailDirtySource(t.Context(), tx, claimed, code, false)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		attempts, wait := state()
		switch i {
		case 1:
			if attempts != 2 {
				t.Fatalf("after two other failures: attempts = %d", attempts)
			}
		case 2:
			if attempts != 1 || wait != time.Minute {
				t.Fatalf("after the first not-found answer: attempts = %d, retry after %v; want 1 and a minute", attempts, wait)
			}
		case 3:
			if attempts != 2 {
				t.Fatalf("after the second not-found answer: attempts = %d, want 2", attempts)
			}
		}
	}
}
