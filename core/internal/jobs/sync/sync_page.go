package sync

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func (w *Worker) persistPage(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, seen *int, delta *tenancy.RepositorySyncDelta, checks *moveChecks, lookups *parentLookups, page []models.Repository) error {
	page, release, err := w.confirmMoves(ctx, conn, id, page, checks)
	if err != nil {
		return err
	}
	// Count only what the page writes: a first sync compares this with the repositories it added.
	*seen += len(page)
	if len(page) == 0 {
		return nil
	}
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		pageDelta, err := tenancy.SyncRepositoriesPage(ctx, tx, id, page, started, release)
		if err != nil {
			return err
		}
		delta.Added += pageDelta.Added
		if err := refreshBranchHistory(ctx, tx, client, id, pageDelta.BranchChanged, started); err != nil {
			return err
		}
		if !pageDelta.ScoreAffected && !pageDelta.PublicExposed {
			return nil
		}
		// Invalidate and book scoring with the page: a retry after a later failure sees these rows
		// already updated and would no longer detect the change. Public snapshots are fenced too.
		update, changed, err := tenancy.InvalidateMetadataSnapshots(ctx, tx, id, pageDelta)
		if err != nil || !changed {
			return err
		}
		if update.InputProvisional {
			return scoring.ScheduleProvisional(ctx, tx, client, id, w.Now())
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: update.Generation}, nil)
		return err
	}); err != nil {
		return err
	}
	return w.resolveForkParents(ctx, conn, id, client, lookups, page)
}

// refreshBranchHistory recollects the whole commit history of a repository whose default branch changed,
// since commits reachable from only one of the two branches may be older than the ordinary lookback.
func refreshBranchHistory(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], id int64, repositories []int64, at time.Time) error {
	marked := false
	for _, repositoryID := range repositories {
		err := contributions.MarkDirtySource(ctx, tx, id, repositoryID, "commits", at, false, true)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		marked = true
	}
	if !marked {
		return nil
	}
	return execution.EnsureIncrementalWake(ctx, tx, client, id, time.Time{})
}
