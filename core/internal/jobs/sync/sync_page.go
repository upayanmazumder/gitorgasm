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

func (w *Worker) persistPage(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, seen *int, delta *tenancy.RepositorySyncDelta, checks *moveChecks, page []models.Repository) error {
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
		marked, err := markBranchHistory(ctx, tx, id, pageDelta.BranchChanged, started)
		if err != nil {
			return err
		}
		if err := w.invalidatePageScores(ctx, tx, client, id, pageDelta); err != nil {
			return err
		}
		if !marked {
			return nil
		}
		// The wake lock comes last, after scoring_state, in the same order as a publication takes them.
		return execution.EnsureIncrementalWake(ctx, tx, client, id, time.Time{})
	}); err != nil {
		return err
	}
	return w.resolveForkParents(ctx, conn, id, page)
}

// invalidatePageScores invalidates and books scoring with the page: a retry after a later failure sees these
// rows already updated and would no longer detect the change. Public snapshots are fenced too.
func (w *Worker) invalidatePageScores(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], id int64, pageDelta tenancy.RepositorySyncDelta) error {
	if !pageDelta.ScoreAffected && !pageDelta.PublicExposed {
		return nil
	}
	update, changed, err := tenancy.InvalidateMetadataSnapshots(ctx, tx, id, pageDelta)
	if err != nil || !changed {
		return err
	}
	if update.InputProvisional {
		return scoring.ScheduleProvisional(ctx, tx, client, id, w.Now())
	}
	_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: update.Generation}, nil)
	return err
}

// markBranchHistory marks the whole commit history of a repository whose default branch changed for
// recollection, since commits reachable from only one of the two branches may be older than the ordinary
// lookback. It reports whether it marked a source; the caller then wakes the drain.
func markBranchHistory(ctx context.Context, tx pgx.Tx, id int64, repositories []int64, at time.Time) (bool, error) {
	marked := false
	for _, repositoryID := range repositories {
		err := contributions.MarkDirtySource(ctx, tx, id, repositoryID, "commits", at, false, true)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, err
		}
		marked = true
	}
	return marked, nil
}

// resolveForkParents looks up each newly seen fork's parent once; an inaccessible parent is stored as "".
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
	var forks []tenancy.ForkWithoutParent
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		forks, err = tenancy.ForksWithoutParent(ctx, tx, id, ids)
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
		case err != nil:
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
