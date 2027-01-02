package contributions_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func TestResetCommitsDropsOnlyStagedCommits(t *testing.T) {
	f := newFixture(t)
	run := f.begin(t, sourceTime)
	f.claim(t, run, 101)
	next := models.ContributionCursor{Phase: models.PhaseCommits}
	f.stage(t, run.ID, 101, models.ContributionPage{Next: next, Events: []models.Contribution{
		contribution("101:commit:old", "commit", "commits", sourceTime.Add(-2*time.Hour)),
		contribution("101:pr_open:1", "pr_open", "pull:1", sourceTime.Add(-2*time.Hour)),
	}})
	f.stage(t, run.ID, 101, models.ContributionPage{Next: next, ResetCommits: true, Events: []models.Contribution{
		contribution("101:commit:new", "commit", "commits", sourceTime.Add(-time.Hour)),
	}})
	rows, err := f.pool.Query(t.Context(), `SELECT event_id FROM staged_contributions WHERE run_id = $1 ORDER BY event_id`, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	staged, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"101:commit:new", "101:pr_open:1"}; !reflect.DeepEqual(staged, want) {
		t.Fatalf("staged = %v, want %v", staged, want)
	}
}
