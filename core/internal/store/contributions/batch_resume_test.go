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

func TestRepositoryPublicationResumesBoundedLegacyCheckpoints(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	run := f.begin(t, sourceTime.Add(time.Hour))
	f.claim(t, run, 101)
	f.claim(t, run, 102)
	for _, event := range []models.Contribution{
		contribution("first", "commit", "commits", sourceTime),
		{RepositoryID: 102, EventID: "second", UserID: 1001, Login: "alice", Kind: "commit", SourceScope: "commits", OccurredAt: sourceTime},
	} {
		f.stage(t, run.ID, event.RepositoryID, models.ContributionPage{
			Events: []models.Contribution{event}, Next: models.ContributionCursor{Phase: models.PhaseDone},
		})
	}
	// Resume the original run: both repositories are already done and require no new pages.
	resumed, err := f.open(ctx, run.WindowEnd.Add(time.Hour))
	if err != nil || resumed == nil || resumed.ID != run.ID || !resumed.WindowEnd.Equal(run.WindowEnd) {
		t.Fatalf("resume changed the collection window: run=%+v err=%v", resumed, err)
	}
	bucket := sourceTime.Add(5 * time.Minute)
	for i, want := range [][]string{{"first"}, {"first", "second"}} {
		var count int
		var booked *time.Time
		if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
			var err error
			count, booked, err = contributions.PublishContributionBatch(ctx, tx, resumed.ID, 11, func() time.Time { return bucket }, 1)
			return err
		}); err != nil || count != 1 || (booked != nil) != (i == 0) {
			t.Fatalf("batch %d: published %d, booked %v, err %v", i, count, booked, err)
		}
		if got := f.ids(t); !slices.Equal(got, want) {
			t.Fatalf("batch %d visible events = %v, want %v", i, got, want)
		}
	}
	if generation := f.publish(t, resumed.ID); generation != 3 {
		t.Fatalf("two partial states and one final state should yield generation 3, got %d", generation)
	}
	var version int
	var covered time.Time
	if err := f.pool.QueryRow(ctx, `SELECT input_version, last_ingested_at FROM scoring_state WHERE installation_id=11`).Scan(&version, &covered); err != nil || version != contributions.InputVersion || !covered.Equal(run.WindowEnd) {
		t.Fatalf("final coverage = %d, %v, %v; want version %d at %v", version, covered, err, contributions.InputVersion, run.WindowEnd)
	}
}
