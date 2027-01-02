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

// Sources a full pass could not list are queued for their own read; other installations and invalid scopes are untouched.
func TestStagedRevalidationQueuesOnlyValidSourcesOfTheRun(t *testing.T) {
	f := newFixture(t)
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, 'a', 1001, 'alice', 'issue_open', $1, false, 'issue:5'),
		(11, 101, 'b', 1001, 'alice', 'issue_close', $1, false, 'issue:5'),
		(11, 101, 'c', 1001, 'alice', 'issue_open', $1, false, 'issue:12'),
		(11, 101, 'd', 1001, 'alice', 'pr_open', $1, false, 'pull:7'),
		(11, 102, 'e', 1001, 'alice', 'issue_open', $1, false, 'issue:6'),
		(22, 202, 'f', 1001, 'alice', 'issue_open', $1, false, 'issue:8')`, sourceTime)
	var numbers []int64
	if err := store.WithWorker(t.Context(), f.worker, 11, func(tx pgx.Tx) error {
		var err error
		numbers, err = contributions.StoredIssueNumbers(t.Context(), tx, 11, 101, models.ContributionWindow{Until: sourceTime})
		return err
	}); err != nil || !slices.Equal(numbers, []int64{5, 12}) {
		t.Fatalf("stored issues = %v, %v", numbers, err)
	}
	run := f.begin(t, sourceTime.Add(time.Hour))
	f.claim(t, run, 101)
	f.stage(t, run.ID, 101, models.ContributionPage{RevalidateScopes: []string{"issue:5", "issue:0", "commits", "issue:12"},
		Next: models.ContributionCursor{Phase: models.PhaseComments}})
	if got := f.dirtyScopes(t); !slices.Equal(got, []string{"11/101/issue:12", "11/101/issue:5"}) {
		t.Fatalf("dirty sources = %v", got)
	}
	var at time.Time
	if err := f.pool.QueryRow(t.Context(), `SELECT event_time FROM contribution_dirty_sources WHERE source_scope = 'issue:5'`).Scan(&at); err != nil || !at.Equal(run.WindowEnd) {
		t.Fatalf("event time = %v, %v; want the run's window end", at, err)
	}
}

func TestIssueInventoryDueOncePerWeekAndNotForWholeHistory(t *testing.T) {
	due := 0
	for day := range 7 {
		until := sourceTime.AddDate(0, 0, day)
		w := models.ContributionWindow{Until: until, ActivitySince: until.Add(-time.Hour)}
		if contributions.IssueInventoryDue(w, 101) {
			due++
			w.ActivitySince = models.HistoryStart
			if contributions.IssueInventoryDue(w, 101) {
				t.Fatal("a whole-history pass lists every issue anyway")
			}
		}
	}
	if due != 1 {
		t.Fatalf("inventories in a week = %d, want 1", due)
	}
}

// A repository with more stored issues than one inventory checks is covered in turn, week by week.
func TestInventoryBatchIsBoundedAndCoversEveryIssueInTurn(t *testing.T) {
	numbers := make([]int64, 2*contributions.MaxInventoryIssues+10)
	for i := range numbers {
		numbers[i] = int64(i + 1)
	}
	seen := map[int64]bool{}
	for week := range 3 {
		batch := contributions.InventoryBatch(numbers, models.ContributionWindow{Until: sourceTime.AddDate(0, 0, 7*week)})
		if len(batch) != contributions.MaxInventoryIssues {
			t.Fatalf("week %d: batch of %d, want %d", week, len(batch), contributions.MaxInventoryIssues)
		}
		for _, n := range batch {
			seen[n] = true
		}
	}
	if len(seen) != len(numbers) {
		t.Fatalf("three weekly inventories checked %d of %d stored issues", len(seen), len(numbers))
	}
	if small := contributions.InventoryBatch([]int64{3, 4}, models.ContributionWindow{Until: sourceTime}); !slices.Equal(small, []int64{3, 4}) {
		t.Fatalf("small repository batch = %v", small)
	}
}
