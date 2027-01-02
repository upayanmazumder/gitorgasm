package contributions_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func (f fixture) firstRequested(t *testing.T, scope string) time.Time {
	t.Helper()
	var at time.Time
	if err := f.pool.QueryRow(t.Context(), `SELECT first_requested_at FROM contribution_dirty_sources
		WHERE installation_id = 11 AND repository_id = 101 AND source_scope = $1`, scope).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// A source keeps its first request through new deliveries, backoff and a move to the pull source.
func TestDirtySourceKeepsItsFirstRequestUntilAcknowledged(t *testing.T) {
	for _, pending := range []bool{false, true} {
		f := newFixture(t)
		if pending {
			f.markAt(t, "pull:40", sourceTime)
		}
		f.markAt(t, "issue:40", sourceTime.Add(time.Hour))
		f.exec(t, `UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '2 days', requested_at = now() - interval '2 days'
			WHERE source_scope = 'issue:40'`)
		first := f.firstRequested(t, "issue:40")
		f.markAt(t, "issue:40", sourceTime.Add(2*time.Hour))
		f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = now() + interval '1 day' WHERE source_scope = 'pull:40'`)
		claimed := f.dirty(t, sourceTime.Add(3*time.Hour))
		if claimed == nil || claimed.SourceScope != "issue:40" {
			t.Fatalf("claimed %+v, want issue:40", claimed)
		}
		f.fail(t, claimed, false)
		if got := f.firstRequested(t, "issue:40"); !got.Equal(first) {
			t.Fatalf("first request moved from %v to %v", first, got)
		}
		f.exec(t, `UPDATE contribution_dirty_sources SET retry_at = now() - interval '1 second' WHERE source_scope = 'issue:40'`)
		claimed = f.dirty(t, sourceTime.Add(4*time.Hour))
		if claimed == nil || claimed.SourceScope != "issue:40" {
			t.Fatalf("claimed %+v, want issue:40", claimed)
		}
		if err := f.reclassify(t, claimed, "pull:40"); err != nil {
			t.Fatal(err)
		}
		if got := f.firstRequested(t, "pull:40"); !got.Equal(first) {
			t.Fatalf("pending=%v: pull source first request = %v, want the issue's %v", pending, got, first)
		}
	}
}

// A busy source publishes every drain while a new delivery lands each time; its age restarts at each published claim.
func TestBusySourceAgeRestartsAtEachPublishedClaim(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:7", sourceTime)
	f.exec(t, `UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '2 days' WHERE source_scope = 'issue:7'`)
	for drain := range 3 {
		claimed := f.dirty(t, sourceTime.Add(time.Duration(drain+1)*time.Hour))
		if claimed == nil || claimed.SourceScope != "issue:7" {
			t.Fatalf("drain %d claimed %+v", drain, claimed)
		}
		f.exec(t, `UPDATE contribution_runs SET started_at = now() - interval '1 minute' WHERE id = $1`, claimed.Run.ID)
		f.claim(t, claimed.Run, 101)
		f.stage(t, claimed.Run.ID, 101, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
		f.markAt(t, "issue:7", sourceTime.Add(time.Duration(drain+1)*time.Hour))
		f.publishDirty(t, claimed)
		if age := time.Since(f.firstRequested(t, "issue:7")); age > 10*time.Minute {
			t.Fatalf("drain %d: age %v after a publication, want the time since the published claim", drain, age)
		}
	}
	// A failed drain publishes nothing, so the age keeps counting from the last published claim.
	first := f.firstRequested(t, "issue:7")
	claimed := f.dirty(t, sourceTime.Add(5*time.Hour))
	f.markAt(t, "issue:7", sourceTime.Add(5*time.Hour))
	f.fail(t, claimed, false)
	if got := f.firstRequested(t, "issue:7"); !got.Equal(first) {
		t.Fatalf("failed drain moved the first request from %v to %v", first, got)
	}
}

// A pull source that already covers the issue's event still takes the issue's older first request.
func TestReclassifyIntoNewerPullKeepsTheOlderFirstRequest(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	f.markAt(t, "pull:40", sourceTime.Add(time.Hour))
	f.exec(t, `UPDATE contribution_dirty_sources SET first_requested_at = now() - interval '2 days', requested_at = now() - interval '2 days'
		WHERE source_scope = 'issue:40'`)
	first := f.firstRequested(t, "issue:40")
	before := f.dirtyRow(t, "pull:40")
	claimed := f.dirty(t, sourceTime.Add(2*time.Hour))
	if claimed == nil || claimed.SourceScope != "issue:40" {
		t.Fatalf("claimed %+v, want issue:40", claimed)
	}
	if err := f.reclassify(t, claimed, "pull:40"); err != nil {
		t.Fatal(err)
	}
	if got := f.firstRequested(t, "pull:40"); !got.Equal(first) {
		t.Fatalf("pull source first request = %v, want the issue's %v", got, first)
	}
	if after := f.dirtyRow(t, "pull:40"); after.Revision != before.Revision || !after.EventTime.Equal(before.EventTime) {
		t.Fatalf("covered pull source changed from %+v to %+v", before, after)
	}
}

// Status reads count only the bound installation's deferred and quarantined sources.
func TestScoringStateReportsOnlyItsOwnFailedSources(t *testing.T) {
	f := newFixture(t)
	f.exec(t, `INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time, retry_at, quarantined_at, last_error_code)
		VALUES (11, 101, 'issue:1', now(), now() + interval '1 hour', NULL, 'github_forbidden'),
		       (11, 102, 'issue:2', now(), now() + interval '2 hours', NULL, 'github_forbidden'),
		       (22, 202, 'issue:3', now(), NULL, now(), 'invalid_object')`)
	var state scores.ScoringState
	if err := store.WithInstallation(t.Context(), testdb.API(t, f.pool), testdb.Session(t, f.pool, f.userID, 11), 11, func(tx pgx.Tx) error {
		var err error
		state, err = scores.GetScoringState(t.Context(), tx, 11, f.userID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !state.PendingWork || state.IngestionFailed || state.QuarantinedSources != 0 || state.DeferredSources != 2 ||
		state.NextRetryAt == nil || time.Until(*state.NextRetryAt) > 61*time.Minute {
		t.Fatalf("state = %+v, want two deferred sources retrying within the hour and no quarantine", state)
	}
}
