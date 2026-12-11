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
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// Worker mirrors an installation and its repositories from GitHub.
type Worker struct {
	river.WorkerDefaults[queue.SyncInstallation]
	Pool        *pgxpool.Pool
	GitHub      *github.Client
	Revocations interface {
		RevokeInstallation(context.Context, int64) error
	}
	Now func() time.Time
}

func (w *Worker) Timeout(*river.Job[queue.SyncInstallation]) time.Duration { return 15 * time.Minute }

// syncLockKey namespaces per-installation advisory locks away from goose and River.
const syncLockKey = `hashtextextended('gitorgasm:sync_installation:' || $1::bigint::text, 0)`

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.SyncInstallation]) error {
	// One connection holds the session lock for the full pass to prevent out-of-order tombstones.
	return execution.WithSessionLock(ctx, w.Pool, syncLockKey, job.Args.InstallationID, func(conn *pgxpool.Conn) error {
		if job.Args.Refresh {
			covered, err := w.refreshCovered(ctx, conn, job.Args.InstallationID)
			if err != nil || covered {
				return err
			}
		}
		return w.sync(ctx, conn, job.Args.InstallationID)
	})
}

// refreshCovered reports whether a sync that finished while this refresh waited already covers it,
// and settles the request if so. The API and the reconcile job check the gap when they queue a
// refresh, but a pass can end in between. Without this, two refreshes would run inside store.SyncGap.
func (w *Worker) refreshCovered(ctx context.Context, conn *pgxpool.Conn, id int64) (bool, error) {
	covered := false
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		until, err := tenancy.RefreshGapUntil(ctx, tx, id, true)
		if err != nil || until == nil {
			return err
		}
		covered = true
		return tenancy.SettleSyncRequest(ctx, tx, id)
	})
	return covered, err
}

func (w *Worker) sync(ctx context.Context, conn *pgxpool.Conn, id int64) (result error) {
	started := time.Now().UTC()
	if w.Now != nil {
		started = w.Now().UTC()
	}
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		return tenancy.SyncStarted(ctx, tx, id, started)
	}); err != nil {
		return err
	}
	seen, finished := 0, false
	code := ""
	defer func() {
		if finished {
			return
		}
		if code == "" {
			code = execution.GitHubFailureCode(result)
		}
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		result = errors.Join(result, execution.WithWorkerConn(finishCtx, conn, id, func(tx pgx.Tx) error {
			return tenancy.SyncFinished(finishCtx, tx, id, seen, code)
		}))
	}()
	inst, err := w.GitHub.GetInstallation(ctx, id)
	if github.IsKind(err, github.KindNotFound) {
		code = "installation_not_found"
		w.GitHub.ForgetInstallation(id)
		if w.Revocations == nil {
			return errors.New("installation revocation store is required")
		}
		return w.Revocations.RevokeInstallation(ctx, id)
	}
	if err != nil {
		code = execution.GitHubFailureCode(err)
		return execution.RetryDecision(err)
	}
	if inst.ID != id || inst.Account == nil {
		code = "github_invalid"
		return errors.New("GitHub returned a different installation identity")
	}
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		return tenancy.UpsertInstallation(ctx, tx, inst)
	}); err != nil {
		return err
	}
	if inst.SuspendedAt != nil {
		code = "installation_suspended"
		return nil
	}
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	var delta tenancy.RepositorySyncDelta
	err = w.GitHub.ListInstallationRepositories(ctx, id, func(page []models.Repository) error {
		seen += len(page)
		if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			pageDelta, err := tenancy.SyncRepositoriesPage(ctx, tx, id, page, started)
			if err != nil {
				return err
			}
			delta.ScoreAffected = delta.ScoreAffected || pageDelta.ScoreAffected
			delta.PublicExposed = delta.PublicExposed || pageDelta.PublicExposed
			if !pageDelta.PublicExposed {
				return nil
			}
			// Fence and drop public snapshots with the page: a later failure retries against rows already
			// updated, and a scoring job for the old generation can no longer republish them.
			update, changed, err := tenancy.InvalidateMetadataSnapshots(ctx, tx, id, pageDelta)
			if err != nil {
				return err
			}
			if changed && update.InputProvisional && update.ProvisionalBucket != nil {
				_, err = client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: id, Bucket: *update.ProvisionalBucket}, nil)
			}
			return err
		}); err != nil {
			return err
		}
		return w.resolveForkParents(ctx, conn, id, page)
	})
	if err != nil {
		code = execution.GitHubFailureCode(err)
		return execution.RetryDecision(err)
	}
	result = execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		tombstoneDelta, err := tenancy.TombstoneUnseenRepositoriesWithDelta(ctx, tx, id, started)
		if err != nil {
			return err
		}
		delta.ScoreAffected = delta.ScoreAffected || tombstoneDelta.ScoreAffected
		delta.PublicExposed = delta.PublicExposed || tombstoneDelta.PublicExposed
		metaUpdate, changed, err := tenancy.InvalidateMetadataSnapshots(ctx, tx, id, delta)
		if err != nil {
			return err
		}
		if changed && metaUpdate.InputProvisional && metaUpdate.ProvisionalBucket != nil {
			if _, err := client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: id, Bucket: *metaUpdate.ProvisionalBucket}, nil); err != nil {
				return err
			}
		}
		if err := tenancy.SyncFinished(ctx, tx, id, seen, ""); err != nil {
			return err
		}
		full := queue.IngestContributions{InstallationID: id}
		queued, err := contributions.LockQueuedIngestionJob(ctx, tx, id, full.Kind(), queue.GitHub)
		if err != nil {
			return err
		}
		if !queued {
			// A full pass starts no sooner than store.SyncGap after the last one. Hold it until that time,
			// whatever the wait: a prior collection that ran late leaves a valid refresh far from it, and
			// a pass dropped here would not come back. The ingest worker applies the same gate, so an
			// early pass would only do nothing. Queued passes coalesce, so repeated syncs add no more.
			last, err := contributions.LastFullCollection(ctx, tx, id)
			if err != nil {
				return err
			}
			var opts *river.InsertOpts
			if contributions.CollectionWait(last, started) > 0 {
				opts = &river.InsertOpts{ScheduledAt: last.WindowEnd.Add(store.SyncGap)}
			}
			if _, err := client.InsertTx(ctx, tx, full, opts); err != nil {
				return err
			}
		}
		if _, err := client.InsertTx(ctx, tx, queue.SyncPeople{InstallationID: id}, nil); err != nil {
			return err
		}
		// A successful sync can recover a score job that exhausted its attempts.
		generation, err := scores.WorkerUnpublishedGeneration(ctx, tx, id)
		if err != nil {
			return err
		}
		if generation > 0 {
			if _, err := client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil); err != nil {
				return err
			}
		}
		dirty, err := contributions.HasDirtySources(ctx, tx, id)
		if err != nil || !dirty {
			return err
		}
		// Webhooks record dirtiness and enqueue independently in their own transaction.
		_, err = client.InsertTx(ctx, tx, queue.IngestIncremental{InstallationID: id}, nil)
		return err
	})
	finished = result == nil
	return result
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
