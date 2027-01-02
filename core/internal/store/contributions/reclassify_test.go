package contributions_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

type dirtyRow struct {
	Revision  int64
	EventTime time.Time
}

func (f fixture) markAt(t *testing.T, scope string, at time.Time) {
	t.Helper()
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		return contributions.MarkDirtySource(t.Context(), tx, 11, 101, scope, at, false, false)
	}); err != nil {
		t.Fatal(err)
	}
}

func (f fixture) dirtyRow(t *testing.T, scope string) *dirtyRow {
	t.Helper()
	var row dirtyRow
	err := f.pool.QueryRow(t.Context(), `SELECT revision, event_time FROM contribution_dirty_sources
		WHERE installation_id = 11 AND repository_id = 101 AND source_scope = $1`, scope).Scan(&row.Revision, &row.EventTime)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return &row
}

func (f fixture) reclassify(t *testing.T, d *contributions.DirtySource, target string) error {
	t.Helper()
	return store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		return contributions.ReclassifyDirtySource(t.Context(), tx, d, target)
	})
}

func (f fixture) runExists(t *testing.T, id int64) bool {
	t.Helper()
	var exists bool
	if err := f.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM contribution_runs WHERE id = $1)`, id).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

func TestReclassifyIssueSourceKeepsThePullSourcePending(t *testing.T) {
	hint := sourceTime.Add(time.Hour)
	for _, tc := range []struct {
		name         string
		pullAt       *time.Time // nil: no pull source is pending
		wantRevision int64
	}{
		{"no pending pull source", nil, 1},
		{"older pull hint", new(sourceTime), 2},
		{"newer pull hint", new(hint.Add(time.Hour)), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			if tc.pullAt != nil {
				f.markAt(t, "pull:40", *tc.pullAt)
			}
			f.markAt(t, "issue:40", hint)
			f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = requested_at - interval '1 day',
				first_requested_at = first_requested_at - interval '1 day' WHERE source_scope = 'issue:40'`)
			claimed := f.dirty(t, hint.Add(2*time.Hour))
			if claimed == nil || claimed.SourceScope != "issue:40" {
				t.Fatalf("claimed %+v, want issue:40", claimed)
			}
			if err := f.reclassify(t, claimed, "pull:40"); err != nil {
				t.Fatal(err)
			}
			if row := f.dirtyRow(t, "issue:40"); row != nil {
				t.Fatalf("issue source still pending: %+v", row)
			}
			pull := f.dirtyRow(t, "pull:40")
			if pull == nil || pull.Revision != tc.wantRevision || pull.EventTime.Before(hint) {
				t.Fatalf("pull source = %+v, want revision %d covering %v", pull, tc.wantRevision, hint)
			}
			if f.runExists(t, claimed.Run.ID) {
				t.Fatal("claimed run was not removed")
			}
			if next := f.dirty(t, hint.Add(3*time.Hour)); next == nil || next.SourceScope != "pull:40" {
				t.Fatalf("next claim = %+v, want pull:40", next)
			}
		})
	}
}

func TestReclassifyLeavesANewerIssueRevisionPending(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	claimed := f.dirty(t, sourceTime.Add(time.Hour))
	newer := sourceTime.Add(2 * time.Hour)
	f.markAt(t, "issue:40", newer)
	if err := f.reclassify(t, claimed, "pull:40"); err != nil {
		t.Fatal(err)
	}
	if row := f.dirtyRow(t, "issue:40"); row == nil || row.Revision != 2 || !row.EventTime.Equal(newer) {
		t.Fatalf("newer issue revision = %+v, want revision 2 at %v", row, newer)
	}
	if f.runExists(t, claimed.Run.ID) {
		t.Fatal("claimed run was not removed")
	}
	next := f.dirty(t, newer.Add(time.Hour))
	if next == nil || next.SourceScope != "issue:40" || next.Revision != 2 || next.Run.ID == claimed.Run.ID {
		t.Fatalf("next claim = %+v, want a new run for revision 2", next)
	}
	if err := f.reclassify(t, next, "pull:40"); err != nil {
		t.Fatal(err)
	}
	if pull := f.dirtyRow(t, "pull:40"); pull == nil || pull.EventTime.Before(newer) {
		t.Fatalf("pull source = %+v, want it to cover the newer hint", pull)
	}
	if row := f.dirtyRow(t, "issue:40"); row != nil {
		t.Fatalf("issue source still pending: %+v", row)
	}
}

func TestReclassifyRejectsAMismatchedTarget(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	claimed := f.dirty(t, sourceTime.Add(time.Hour))
	for _, target := range []string{"pull:41", "issue:40", "comment:40"} {
		if err := f.reclassify(t, claimed, target); err == nil {
			t.Fatalf("reclassify as %q succeeded", target)
		}
	}
	if row := f.dirtyRow(t, "issue:40"); row == nil || !f.runExists(t, claimed.Run.ID) {
		t.Fatal("rejected reclassification changed the source or its run")
	}
}

func TestReclassifiedPullSourceKeepsTheIssueQueuePosition(t *testing.T) {
	f := newFixture(t)
	f.markAt(t, "issue:40", sourceTime)
	f.markAt(t, "issue:41", sourceTime)
	f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = now() - CASE source_scope WHEN 'issue:40' THEN interval '2 days' ELSE interval '1 day' END`)
	claimed := f.dirty(t, sourceTime.Add(time.Hour))
	if claimed == nil || claimed.SourceScope != "issue:40" {
		t.Fatalf("claimed %+v, want issue:40", claimed)
	}
	if err := f.reclassify(t, claimed, "pull:40"); err != nil {
		t.Fatal(err)
	}
	if next := f.dirty(t, sourceTime.Add(2*time.Hour)); next == nil || next.SourceScope != "pull:40" {
		t.Fatalf("next claim = %+v, want pull:40 ahead of the later issue:41", next)
	}
}
