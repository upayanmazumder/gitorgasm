package sync

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func (w *Worker) persistPage(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, seen *int, delta *tenancy.RepositorySyncDelta, page []models.Repository) error {
	*seen += len(page)
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		pageDelta, err := tenancy.SyncRepositoriesPage(ctx, tx, id, page, started)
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
	return w.resolveForkParents(ctx, conn, id, page)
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

// resolveForkParents looks up every fork's parent on each sync, so a moved parent, a renamed parent
// branch or a newly visible parent replaces the stored one. An inaccessible parent is stored as "", and a
// failed lookup keeps a stored parent.
func (w *Worker) resolveForkParents(ctx context.Context, conn *pgxpool.Conn, id int64, page []models.Repository) error {
	ids := make([]int64, 0, len(page))
	for _, r := range page {
		if r.Fork {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var forks []tenancy.Fork
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		forks, err = tenancy.Forks(ctx, tx, id, ids)
		return err
	}); err != nil {
		return err
	}
	for _, fork := range forks {
		owner, name, ok := strings.Cut(fork.FullName, "/")
		if !ok {
			continue
		}
		parentName, parentBranch := "", ""
		repo, err := w.GitHub.GetRepository(ctx, id, owner, name)
		switch {
		case github.IsKind(err, github.KindNotFound), github.IsKind(err, github.KindForbidden):
			if fork.Resolved {
				continue // The fork itself is hidden, which says nothing new about its parent.
			}
		case err != nil:
			if fork.Resolved {
				continue // The lookup is best effort once a parent is stored, so a failure keeps it.
			}
			return err
		case repo.Parent != nil:
			parentName, parentBranch = repo.Parent.FullName, repo.Parent.DefaultBranch
		}
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			return tenancy.SetRepositoryParent(ctx, tx, id, fork.ID, parentName, parentBranch)
		}); err != nil {
			return err
		}
	}
	return nil
}
