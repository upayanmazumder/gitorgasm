package contributions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func (f fixture) dirtyScopes(t *testing.T) []string {
	t.Helper()
	rows, err := f.pool.Query(t.Context(), `SELECT installation_id::text || '/' || repository_id::text || '/' || source_scope
		FROM contribution_dirty_sources ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return scopes
}

// A complete comment scan that did not return a stored comment keeps its event and asks for
// that comment to be read on its own; comments the scan returned are replaced as before.
func TestCompletedCommentKindKeepsUnseenCommentsAndMarksThemForReading(t *testing.T) {
	f := newFixture(t)
	old := sourceTime.AddDate(0, -2, 0)
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, '101:comment:1', 1001, 'alice', 'comment', $1, false, 'comment:1'),
		(11, 101, '101:comment:2', 1001, 'alice', 'comment', $1, false, 'comment:2'),
		(11, 101, '101:review_comment:5', 1001, 'alice', 'review_comment', $1, false, 'review_comment:5'),
		(11, 101, '101:review_comment:6', 1001, 'alice', 'review_comment', $1, false, 'review_comment:6'),
		(11, 102, '102:comment:7', 1001, 'alice', 'comment', $1, false, 'comment:7'),
		(22, 202, '202:comment:8', 1001, 'alice', 'comment', $1, false, 'comment:8')`, old)
	f.exec(t, `INSERT INTO scoring_state (installation_id, generation, input_version, last_ingested_at, data_as_of)
		VALUES (11, 7, $2, $1, $1)`, sourceTime, contributions.InputVersion)
	// A pending delivery for a comment keeps its own revision.
	f.markAt(t, "review_comment:6", sourceTime)
	run := f.begin(t, sourceTime.Add(time.Hour))
	f.claim(t, run, 101)
	f.claim(t, run, 102)
	seen := contribution("101:comment:1", "comment", "comment:1", old)
	added := contribution("101:comment:3", "comment", "comment:3", sourceTime)
	f.stage(t, run.ID, 101, models.ContributionPage{Events: []models.Contribution{seen, added},
		CompletedKinds: []string{"comment", "review_comment"}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.stage(t, run.ID, 102, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publish(t, run.ID)
	want := []string{"101:comment:1", "101:comment:2", "101:comment:3", "101:review_comment:5", "101:review_comment:6", "102:comment:7"}
	if got := f.ids(t); !slices.Equal(got, want) {
		t.Fatalf("events = %v, want unseen comments kept: %v", got, want)
	}
	if got, want := f.dirtyScopes(t), []string{"11/101/comment:2", "11/101/review_comment:5", "11/101/review_comment:6"}; !slices.Equal(got, want) {
		t.Fatalf("dirty sources = %v, want %v", got, want)
	}
	var revision int64
	if err := f.pool.QueryRow(t.Context(), `SELECT revision FROM contribution_dirty_sources WHERE source_scope = 'review_comment:6'`).Scan(&revision); err != nil || revision != 1 {
		t.Fatalf("pending revision = %d, %v; want it untouched", revision, err)
	}
}

// A full-history rebuild replaces the comments it returned and keeps each unseen comment until its own read settles it.
func TestFullHistoryRebuildMarksUnseenCommentsForReading(t *testing.T) {
	f := newFixture(t)
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, '101:comment:1', 1001, 'alice', 'comment', $1, false, 'comment:1'),
		(11, 101, '101:comment:2', 1001, 'alice', 'comment', $1, false, 'comment:2')`, sourceTime)
	run := f.begin(t, sourceTime.Add(time.Hour))
	if !run.FullHistory {
		t.Fatal("first run is not a full-history rebuild")
	}
	f.claim(t, run, 101)
	f.stage(t, run.ID, 101, models.ContributionPage{Events: []models.Contribution{contribution("101:comment:1", "comment", "comment:1", sourceTime.Add(time.Minute))},
		CompletedKinds: []string{"comment", "review_comment"}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publish(t, run.ID)
	var seenAt time.Time
	if err := f.pool.QueryRow(t.Context(), `SELECT occurred_at FROM contribution_events WHERE event_id = '101:comment:1'`).Scan(&seenAt); err != nil || !seenAt.Equal(sourceTime.Add(time.Minute)) {
		t.Fatalf("returned comment occurred_at = %v, %v; want the pass's version", seenAt, err)
	}
	if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) {
		t.Fatalf("events = %v, want the unseen comment kept", got)
	}
	if got := f.dirtyScopes(t); !slices.Equal(got, []string{"11/101/comment:2"}) {
		t.Fatalf("dirty sources = %v, want the unseen comment", got)
	}
}
