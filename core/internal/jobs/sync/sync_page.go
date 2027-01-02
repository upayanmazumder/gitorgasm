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
	return w.resolveForkParents(ctx, conn, id, client, started, lookups, page)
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

// parentLookups is one sync's state of its parent lookups.
type parentLookups struct {
	// paused is set by a rate limit; the sync's remaining forks keep their stored parents.
	paused bool
}

// resolveForkParents looks up every fork's parent on each sync, so a moved parent, a renamed parent branch or a
// parent that became readable or unreadable replaces the stored one. A private parent is read with the same
// installation: one it cannot read is stored by name without a branch. A fork that already has a stored parent
// keeps it when a lookup fails, and a change of the stored parent recounts the fork's commits.
func (w *Worker) resolveForkParents(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], at time.Time, lookups *parentLookups, page []models.Repository) error {
	ids := make([]int64, 0, len(page))
	for _, r := range page {
		if r.Fork {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 || lookups.paused {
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
		if lookups.paused {
			return nil
		}
		owner, name, ok := strings.Cut(fork.FullName, "/")
		if !ok {
			continue
		}
		parentName, parentBranch, err := w.lookUpParent(ctx, id, owner, name)
		if err != nil {
			if github.IsKind(err, github.KindRateLimited) {
				lookups.paused = true
			}
			if fork.Resolved {
				continue // The lookup is best effort once a parent is stored, so a failure keeps it.
			}
			if parentName == "" {
				return err
			}
			// Only the private parent's own read failed: a fork seen for the first time stores the parent as the fork
			// names it, as before, and a later sync checks whether it can be read.
		}
		if parentName == "" && fork.Resolved {
			continue // The fork itself is hidden, which says nothing new about its parent.
		}
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			changed, err := tenancy.SetRepositoryParent(ctx, tx, id, fork.ID, parentName, parentBranch)
			if err != nil || !changed {
				return err
			}
			// Commits counted with the old parent were counted by another rule, so the whole history is counted again.
			return refreshBranchHistory(ctx, tx, client, id, []int64{fork.ID}, at)
		}); err != nil {
			return err
		}
	}
	return nil
}

// lookUpParent returns a fork's parent and the parent's default branch. The branch is empty for a private
// parent that this installation cannot read, and both are empty when the fork itself cannot be read. When only
// the private parent's read fails, the parent is returned as the fork names it together with that error.
func (w *Worker) lookUpParent(ctx context.Context, id int64, owner, name string) (string, string, error) {
	repo, err := w.GitHub.GetRepository(ctx, id, owner, name)
	switch {
	case github.IsKind(err, github.KindNotFound), github.IsKind(err, github.KindForbidden):
		return "", "", nil
	case err != nil:
		return "", "", err
	case repo.Parent == nil || repo.Parent.FullName == "":
		return "", "", nil
	case !repo.Parent.Private:
		return repo.Parent.FullName, repo.Parent.DefaultBranch, nil
	}
	parentOwner, parentName, ok := strings.Cut(repo.Parent.FullName, "/")
	if !ok {
		return "", "", nil
	}
	parent, err := w.GitHub.GetRepository(ctx, id, parentOwner, parentName)
	switch {
	case github.IsKind(err, github.KindNotFound), github.IsKind(err, github.KindForbidden):
		return repo.Parent.FullName, "", nil
	case err != nil:
		return repo.Parent.FullName, repo.Parent.DefaultBranch, err
	}
	return repo.Parent.FullName, parent.DefaultBranch, nil
}
