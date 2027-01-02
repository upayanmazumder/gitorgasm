package contributions_test

import (
	"slices"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// issuePass is one windowed pass of repository 101 whose complete issue inventory did not list some stored issues.
type issuePass struct {
	f   fixture
	run *contributions.ContributionRun
}

func (f fixture) startIssuePass(t *testing.T, at time.Time, fullHistory bool) issuePass {
	t.Helper()
	p := issuePass{f: f, run: f.begin(t, at)}
	f.exec(t, `UPDATE contribution_runs SET full_history = $2 WHERE id = $1`, p.run.ID, fullHistory)
	f.claim(t, p.run, 101)
	f.claim(t, p.run, 102)
	return p
}

// inventory stages the end of the complete issue inventory, as the collector emits it.
func (p issuePass) inventory(t *testing.T, unlisted ...string) {
	t.Helper()
	p.f.stage(t, p.run.ID, 101, models.ContributionPage{RevalidateScopes: unlisted, UnlistedIssues: unlisted,
		Next: models.ContributionCursor{Phase: models.PhaseComments}})
}

// finish stages the events of the read issues after the inventory page, then publishes the run.
func (p issuePass) finish(t *testing.T, read ...models.Contribution) {
	t.Helper()
	scopes := make([]string, 0, len(read))
	for _, e := range read {
		scopes = append(scopes, e.SourceScope)
	}
	p.f.stage(t, p.run.ID, 101, models.ContributionPage{Events: read, CompletedScopes: scopes,
		Next: models.ContributionCursor{Phase: models.PhaseDone}})
	p.f.stage(t, p.run.ID, 102, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	p.f.publish(t, p.run.ID)
}

var (
	issue5Open  = contribution("101:issue_open:5005", "issue_open", "issue:5", sourceTime)
	issue5Close = contribution("101:issue_close:1", "issue_close", "issue:5", sourceTime)
	issue6Open  = contribution("101:issue_open:6006", "issue_open", "issue:6", sourceTime)
)

// seedIssues publishes issue:5 and issue:6, then queues issue:5 for its own read.
func seedIssues(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	f.startIssuePass(t, sourceTime.Add(time.Hour), true).finish(t, issue5Open, issue5Close, issue6Open)
	f.mark(t, "issue:5", false, false)
	return f
}

func (f fixture) issueRevision(t *testing.T, scope string) (revision int64, quarantined bool) {
	t.Helper()
	if err := f.pool.QueryRow(t.Context(), `SELECT revision, quarantined_at IS NOT NULL FROM contribution_dirty_sources
		WHERE installation_id = 11 AND repository_id = 101 AND source_scope = $1`, scope).Scan(&revision, &quarantined); err != nil {
		t.Fatal(err)
	}
	return revision, quarantined
}

// issues/get answers 404 also for an issue moved to a repository the installation cannot read, so an issue is retired,
// with its rollup, only once its own repeated read answered 404 and a complete inventory that began after it did not list it.
func TestUnlistedIssueIsRetiredAfterRepeated404sAndALaterInventory(t *testing.T) {
	f := seedIssues(t)
	f.answer404(t, "issue:5")
	f.answer404(t, "issue:5")
	p := f.startIssuePass(t, sourceTime.Add(2*time.Hour), false)
	p.inventory(t, "issue:5")
	p.finish(t)
	if got := f.ids(t); !slices.Equal(got, []string{"101:issue_open:6006"}) {
		t.Fatalf("events = %v, want issue:5 retired", got)
	}
	if got := f.dirtyScopes(t); len(got) != 0 {
		t.Fatalf("dirty sources = %v, want the retired row deleted", got)
	}
	f.assertRollupsMatchRebuild(t)
}

// One of the two alone, a single 404, a 404 the inventory did not follow, or a newer request keeps the issue and its source.
func TestUnlistedIssueIsKeptWithoutBothRepeated404sAndALaterInventory(t *testing.T) {
	kept := func(t *testing.T, f fixture) {
		t.Helper()
		if got := f.ids(t); !slices.Equal(got, []string{"101:issue_close:1", "101:issue_open:5005", "101:issue_open:6006"}) {
			t.Fatalf("events = %v, want issue:5 kept", got)
		}
		if got := f.dirtyScopes(t); !slices.Equal(got, []string{"11/101/issue:5"}) {
			t.Fatalf("dirty sources = %v, want issue:5 still queued", got)
		}
	}
	t.Run("inventory only", func(t *testing.T) {
		f := seedIssues(t)
		p := f.startIssuePass(t, sourceTime.Add(2*time.Hour), false)
		p.inventory(t, "issue:5")
		p.finish(t)
		kept(t, f)
	})
	t.Run("one passing 404", func(t *testing.T) {
		f := seedIssues(t)
		f.answer404(t, "issue:5")
		p := f.startIssuePass(t, sourceTime.Add(2*time.Hour), false)
		p.inventory(t, "issue:5")
		p.finish(t)
		kept(t, f)
	})
	t.Run("404 only", func(t *testing.T) {
		f := seedIssues(t)
		f.answer404(t, "issue:5")
		f.answer404(t, "issue:5")
		f.startIssuePass(t, sourceTime.Add(2*time.Hour), false).finish(t)
		kept(t, f)
	})
	t.Run("404 but listed", func(t *testing.T) {
		f := seedIssues(t)
		f.answer404(t, "issue:5")
		f.answer404(t, "issue:5")
		p := f.startIssuePass(t, sourceTime.Add(2*time.Hour), false)
		p.inventory(t)
		p.finish(t)
		kept(t, f)
	})
	t.Run("404 during the inventory", func(t *testing.T) {
		f := seedIssues(t)
		f.answer404(t, "issue:5")
		p := f.startIssuePass(t, sourceTime.Add(2*time.Hour), false)
		f.answer404(t, "issue:5")
		p.inventory(t, "issue:5")
		p.finish(t)
		kept(t, f)
	})
	t.Run("request after the inventory began", func(t *testing.T) {
		f := seedIssues(t)
		f.answer404(t, "issue:5")
		f.answer404(t, "issue:5")
		p := f.startIssuePass(t, sourceTime.Add(2*time.Hour), false)
		f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = clock_timestamp() WHERE source_scope = 'issue:5'`)
		p.inventory(t, "issue:5")
		p.finish(t)
		kept(t, f)
	})
}

// A quarantined issue the inventory does not list is read once more, once for each inventory: the same listing
// staged again after the issue was quarantined anew leaves it quarantined, and the next inventory reopens it.
func TestQuarantinedUnlistedIssueIsReopenedOncePerInventory(t *testing.T) {
	f := seedIssues(t)
	f.exec(t, `UPDATE contribution_dirty_sources SET quarantined_at = clock_timestamp() WHERE source_scope = 'issue:5'`)
	p := f.startIssuePass(t, sourceTime.Add(2*time.Hour), false)
	p.inventory(t, "issue:5")
	if revision, quarantined := f.issueRevision(t, "issue:5"); quarantined || revision != 2 {
		t.Fatalf("after the inventory: revision %d quarantined %v, want a new runnable revision", revision, quarantined)
	}
	f.exec(t, `UPDATE contribution_dirty_sources SET quarantined_at = clock_timestamp() WHERE source_scope = 'issue:5'`)
	p.inventory(t, "issue:5")
	if revision, quarantined := f.issueRevision(t, "issue:5"); !quarantined || revision != 2 {
		t.Fatalf("the same inventory again: revision %d quarantined %v, want it left quarantined", revision, quarantined)
	}
	p.finish(t)
	next := f.startIssuePass(t, sourceTime.Add(3*time.Hour), false)
	next.inventory(t, "issue:5")
	if revision, quarantined := f.issueRevision(t, "issue:5"); quarantined || revision != 3 {
		t.Fatalf("the next inventory: revision %d quarantined %v, want it reopened", revision, quarantined)
	}
	if got := f.ids(t); len(got) != 3 {
		t.Fatalf("events = %v, want every event kept", got)
	}
}

// A full-history pass lists issues page by page, and a page shift can hide an issue that still exists: an issue it
// did not read keeps its events and is queued for its own read, while an issue it read is replaced.
func TestFullHistoryPassKeepsAndQueuesAnIssueItDidNotRead(t *testing.T) {
	f := newFixture(t)
	f.startIssuePass(t, sourceTime.Add(time.Hour), true).finish(t, issue5Open, issue5Close, issue6Open)
	reread := contribution("101:issue_open:6006", "issue_open", "issue:6", sourceTime.Add(time.Minute))
	f.startIssuePass(t, sourceTime.Add(2*time.Hour), true).finish(t, reread)
	if got := f.ids(t); !slices.Equal(got, []string{"101:issue_close:1", "101:issue_open:5005", "101:issue_open:6006"}) {
		t.Fatalf("events = %v, want the unread issue kept", got)
	}
	if got := f.dirtyScopes(t); !slices.Equal(got, []string{"11/101/issue:5"}) {
		t.Fatalf("dirty sources = %v, want the unread issue queued", got)
	}
	if at := f.eventValue(t, "101:issue_open:6006", "occurred_at"); at == "" {
		t.Fatal("the read issue is missing")
	}
}
