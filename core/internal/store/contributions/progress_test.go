package contributions_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func TestPendingRunKindKeepsPausedPassAheadOfNewerSourceWork(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	assertKind := func(want string) {
		t.Helper()
		var got string
		err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
			var err error
			got, err = contributions.PendingRunKind(ctx, tx, 11)
			return err
		})
		if err != nil || got != want {
			t.Fatalf("pending kind=%q want=%q err=%v", got, want, err)
		}
	}
	// Old-version staging cannot block the historical upgrade indefinitely.
	f.exec(t, `INSERT INTO contribution_runs (installation_id, window_end, input_version) VALUES (11, $1, 0)`, sourceTime)
	assertKind("")
	run := f.begin(t, sourceTime)
	f.claim(t, run, 101)
	f.mark(t, "issue:3", false, false)
	assertKind("full")
	resumed, err := f.open(ctx, sourceTime.Add(time.Hour))
	if err != nil || resumed == nil || resumed.ID != run.ID {
		t.Fatalf("paused full pass lost: %+v %v", resumed, err)
	}
	assertKind("full")
	for _, repositoryID := range []int64{101, 102} {
		f.claim(t, resumed, repositoryID)
		f.stage(t, resumed.ID, repositoryID, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	}
	f.publish(t, run.ID)
	assertKind("")
	source := f.dirty(t, sourceTime.Add(2*time.Hour))
	if source == nil {
		t.Fatal("dirty source disappeared while earlier full run completed")
	}
	assertKind("scoped")
	// Reopening the full-run path cannot hide the unfinished scoped pass.
	if run, err := f.open(ctx, sourceTime.Add(3*time.Hour)); err != nil || run != nil {
		t.Fatalf("scoped pass incorrectly exposed as full: %+v %v", run, err)
	}
	assertKind("scoped")
	f.claim(t, source.Run, 101)
	f.stage(t, source.Run.ID, 101, models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	f.publishDirty(t, source)
	assertKind("")
}

func TestWorkerContributionProgressRejectsMissingAndForeignContext(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	run := f.begin(t, sourceTime)
	f.claim(t, run, 101)
	for _, tc := range []struct {
		name           string
		installationID int64
	}{
		{name: "missing"},
		{name: "foreign", installationID: 22},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scoped := func(fn func(pgx.Tx) error) error {
				return pgx.BeginFunc(ctx, f.worker, func(tx pgx.Tx) error {
					if tc.installationID != 0 {
						if err := store.BindWorker(ctx, tx, tc.installationID); err != nil {
							return err
						}
					}
					return fn(tx)
				})
			}
			if err := scoped(func(tx pgx.Tx) error {
				repos, err := tenancy.WorkerListRepositories(ctx, tx, 11, nil, 100)
				if err == nil && len(repos) != 0 {
					t.Fatalf("unbound tenant repositories visible: %+v", repos)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := scoped(func(tx pgx.Tx) error {
				open, err := contributions.OpenContributionRun(ctx, tx, 11, sourceTime)
				if err == nil && open != nil {
					t.Fatalf("unbound contribution run visible: %+v", open)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if err := scoped(func(tx pgx.Tx) error {
				_, err := contributions.BeginContributionRun(ctx, tx, 11, sourceTime)
				return err
			}); err == nil {
				t.Fatal("unbound contribution run creation succeeded")
			}
			if err := scoped(func(tx pgx.Tx) error {
				return contributions.StageContributionPage(ctx, tx, run.ID, 101,
					models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
			}); err == nil {
				t.Fatal("unbound contribution checkpoint succeeded")
			}
			if err := scoped(func(tx pgx.Tx) error {
				_, err := contributions.PublishContributionRun(ctx, tx, run.ID, 11)
				return err
			}); err == nil {
				t.Fatal("unbound contribution publication succeeded")
			}
		})
	}
	if progress := f.claim(t, run, 101); progress.Finished() {
		t.Fatal("denied checkpoints advanced owned progress")
	}
}
