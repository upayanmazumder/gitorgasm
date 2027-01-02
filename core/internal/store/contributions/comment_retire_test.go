package contributions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

var commentKinds = []string{"comment", "review_comment"}

// commentPass runs one complete comment scan of repository 101 that returns the listed comments.
type commentPass struct {
	f   fixture
	run *contributions.ContributionRun
	at  time.Time
}

func (f fixture) startCommentPass(t *testing.T, at time.Time) commentPass {
	t.Helper()
	p := commentPass{f: f, run: f.begin(t, at), at: at}
	f.claim(t, p.run, 101)
	f.claim(t, p.run, 102)
	return p
}

func (p commentPass) finish(t *testing.T, scopes ...string) {
	t.Helper()
	events := make([]models.Contribution, 0, len(scopes))
	for _, scope := range scopes {
		events = append(events, contribution("101:"+scope, "comment", scope, sourceTime))
	}
	p.f.stage(t, p.run.ID, 101, models.ContributionPage{Events: events, CompletedKinds: commentKinds,
		Next: models.ContributionCursor{Phase: models.PhaseDone}})
	p.f.stage(t, p.run.ID, 102, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	p.f.publish(t, p.run.ID)
}

// answer404 records a failed read of each comment as github_not_found, as the incremental worker does.
func (f fixture) answer404(t *testing.T, scopes ...string) {
	t.Helper()
	f.exec(t, `UPDATE contribution_dirty_sources SET attempts = attempts + 1, last_attempt_at = clock_timestamp(),
		last_error_code = 'github_not_found', retry_at = clock_timestamp() + interval '1 day'
		WHERE installation_id = 11 AND repository_id = 101 AND source_scope = ANY($1)`, scopes)
}

func (f fixture) commentRollup(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(t.Context(), `SELECT COALESCE(sum(event_count), 0) FROM contribution_daily_rollups
		WHERE installation_id = 11 AND repository_id = 101 AND kind = 'comment'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// seedComments publishes comment:1 and comment:2, then a scan that omits comment:1, which asks for its own read.
func seedComments(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	f.startCommentPass(t, sourceTime.Add(time.Hour)).finish(t, "comment:1", "comment:2")
	f.startCommentPass(t, sourceTime.Add(2*time.Hour)).finish(t, "comment:2")
	if got := f.dirtyScopes(t); !slices.Equal(got, []string{"11/101/comment:1"}) {
		t.Fatalf("dirty sources = %v, want the unseen comment", got)
	}
	return f
}

// A comment GitHub never reported deleted is retired with its rollup once its own read answered 404 and a
// complete scan that began after that read did not return it either.
func TestUnseenCommentIsRetiredAfterA404AndALaterScan(t *testing.T) {
	f := seedComments(t)
	f.answer404(t, "comment:1")
	f.startCommentPass(t, sourceTime.Add(3*time.Hour)).finish(t, "comment:2")
	if got := f.ids(t); !slices.Equal(got, []string{"101:comment:2"}) {
		t.Fatalf("events = %v, want the missing comment retired", got)
	}
	if got := f.commentRollup(t); got != 1 {
		t.Fatalf("comment rollup = %d, want 1", got)
	}
	if got := f.dirtyScopes(t); len(got) != 0 {
		t.Fatalf("dirty sources = %v, want the retired row deleted", got)
	}
	f.assertRollupsMatchRebuild(t)
	// A wrong retirement repairs itself: the next scan that lists the comment counts it again.
	f.startCommentPass(t, sourceTime.Add(4*time.Hour)).finish(t, "comment:1", "comment:2")
	if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) || f.commentRollup(t) != 2 {
		t.Fatalf("events = %v rollup = %d, want the visible comment counted again", got, f.commentRollup(t))
	}
}

// A comment is kept when the scan alone, or the 404 alone, says it is missing, or when the scan returns it.
func TestUnseenCommentIsKeptWithoutBothA404AndALaterScan(t *testing.T) {
	t.Run("scan only", func(t *testing.T) {
		f := seedComments(t)
		f.startCommentPass(t, sourceTime.Add(3*time.Hour)).finish(t, "comment:2")
		if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) {
			t.Fatalf("events = %v, want the comment kept", got)
		}
	})
	t.Run("404 during the scan", func(t *testing.T) {
		f := seedComments(t)
		p := f.startCommentPass(t, sourceTime.Add(3*time.Hour))
		f.answer404(t, "comment:1")
		p.finish(t, "comment:2")
		if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) {
			t.Fatalf("events = %v, want the comment kept until a scan that began after the 404", got)
		}
		if got := f.dirtyScopes(t); !slices.Equal(got, []string{"11/101/comment:1"}) {
			t.Fatalf("dirty sources = %v, want the row kept", got)
		}
	})
	t.Run("scan returns it", func(t *testing.T) {
		f := seedComments(t)
		f.answer404(t, "comment:1")
		f.startCommentPass(t, sourceTime.Add(3*time.Hour)).finish(t, "comment:1", "comment:2")
		if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) || f.commentRollup(t) != 2 {
			t.Fatalf("events = %v rollup = %d, want the returned comment kept", got, f.commentRollup(t))
		}
	})
	t.Run("request after the scan began", func(t *testing.T) {
		f := seedComments(t)
		f.answer404(t, "comment:1")
		p := f.startCommentPass(t, sourceTime.Add(3*time.Hour))
		f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = clock_timestamp() WHERE source_scope = 'comment:1'`)
		p.finish(t, "comment:2")
		if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) {
			t.Fatalf("events = %v, want the comment kept for the newer request", got)
		}
	})
}

// A webhook revision after the 404 clears its failure (reset_dirty_source_failure), so a later scan that does not
// return the comment keeps the event and the source is read again.
func TestNewerRevisionAfterA404KeepsTheUnseenComment(t *testing.T) {
	f := seedComments(t)
	f.answer404(t, "comment:1")
	f.markAt(t, "comment:1", sourceTime)
	f.startCommentPass(t, sourceTime.Add(3*time.Hour)).finish(t, "comment:2")
	if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) {
		t.Fatalf("events = %v, want the comment kept", got)
	}
	var attempts int
	var code *string
	if err := f.pool.QueryRow(t.Context(), `SELECT attempts, last_error_code FROM contribution_dirty_sources
		WHERE source_scope = 'comment:1'`).Scan(&attempts, &code); err != nil || attempts != 0 || code != nil {
		t.Fatalf("source = attempts %d code %v (%v), want a pending revision", attempts, code, err)
	}
}

// Each comment of a deleted issue is missing from the first scan, answers 404 to its own read and is gone after the second scan.
func TestCommentsOfADeletedIssueAreRetiredAfterTheSecondScan(t *testing.T) {
	f := newFixture(t)
	f.startCommentPass(t, sourceTime.Add(time.Hour)).finish(t, "comment:1", "comment:2", "comment:3", "comment:4")
	f.startCommentPass(t, sourceTime.Add(2*time.Hour)).finish(t, "comment:4")
	f.answer404(t, "comment:1", "comment:2", "comment:3")
	f.startCommentPass(t, sourceTime.Add(3*time.Hour)).finish(t, "comment:4")
	if got := f.ids(t); !slices.Equal(got, []string{"101:comment:4"}) || f.commentRollup(t) != 1 {
		t.Fatalf("events = %v rollup = %d, want only the surviving comment", got, f.commentRollup(t))
	}
	if got := f.dirtyScopes(t); len(got) != 0 {
		t.Fatalf("dirty sources = %v, want none", got)
	}
}

// A webhook for the comment that commits while the publication runs either keeps the event, or leaves its newer
// revision pending so the source is read again and brings the event back.
func TestWebhookDuringRetirementKeepsTheCommentOrItsRevision(t *testing.T) {
	f := seedComments(t)
	f.answer404(t, "comment:1")
	p := f.startCommentPass(t, sourceTime.Add(3*time.Hour))
	f.stage(t, p.run.ID, 101, models.ContributionPage{Events: []models.Contribution{contribution("101:comment:2", "comment", "comment:2", sourceTime)},
		CompletedKinds: commentKinds, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.stage(t, p.run.ID, 102, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	webhook, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = webhook.Rollback(t.Context()) }()
	if err := contributions.MarkDirtySource(t.Context(), webhook, 11, 101, "comment:1", sourceTime, false, false); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
			_, err := contributions.PublishContributionRun(t.Context(), tx, p.run.ID, 11)
			return err
		})
	}()
	// The publication waits on the webhook's row, then the webhook commits.
	waitForLockWait(t, f, done)
	if err := webhook.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	events := f.ids(t)
	var attempts int
	err = f.pool.QueryRow(t.Context(), `SELECT attempts FROM contribution_dirty_sources WHERE source_scope = 'comment:1'`).Scan(&attempts)
	pending := err == nil && attempts == 0
	if !slices.Contains(events, "101:comment:1") && !pending {
		t.Fatalf("events = %v, source pending = %t (%v); want the event kept or the new revision pending", events, pending, err)
	}
	f.assertRollupsMatchRebuild(t)
}

// waitForLockWait returns once a backend waits on a lock, or once the publication finished without waiting.
func waitForLockWait(t *testing.T, f fixture, done chan error) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for len(done) == 0 {
		var waiting int
		if err := f.pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 || time.Now().After(deadline) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A quarantined comment that a complete scan did not return is not acknowledged without its own read:
// the pass acknowledges the quarantine first and then marks the comment as a new, runnable row.
func TestQuarantinedUnseenCommentGetsItsOwnRead(t *testing.T) {
	f := seedComments(t)
	f.exec(t, `UPDATE contribution_dirty_sources SET attempts = 1, last_attempt_at = clock_timestamp(),
		last_error_code = 'invalid_object', quarantined_at = clock_timestamp() WHERE source_scope = 'comment:1'`)
	f.startCommentPass(t, sourceTime.Add(3*time.Hour)).finish(t, "comment:2")
	var quarantined bool
	if err := f.pool.QueryRow(t.Context(), `SELECT quarantined_at IS NOT NULL FROM contribution_dirty_sources
		WHERE source_scope = 'comment:1'`).Scan(&quarantined); err != nil || quarantined {
		t.Fatalf("quarantined = %t (%v); want a runnable row that reads the comment", quarantined, err)
	}
	if got := f.ids(t); !slices.Equal(got, []string{"101:comment:1", "101:comment:2"}) {
		t.Fatalf("events = %v, want the comment kept until its read", got)
	}
}
