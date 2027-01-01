package incremental

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	githubcontributions "github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func (w *Worker) collectSource(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, deadline time.Time) error {
	var repo tenancy.Repository
	err := execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		var err error
		repo, err = contributions.DirtyRepository(ctx, tx, source.InstallationID, source.RepositoryID)
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return w.preserveSource(ctx, conn, source, "repository_unavailable")
		}
		return err
	}
	owner, name, ok := strings.Cut(repo.FullName, "/")
	if !ok || owner == "" || name != repo.Name {
		return fmt.Errorf("invalid repository name for %d", repo.GitHubID)
	}
	var progress contributions.RunRepository
	err = execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		var err error
		progress, err = contributions.ClaimRunRepository(ctx, tx, source.Run, source.RepositoryID)
		return err
	})
	if err != nil {
		return err
	}
	if progress.Cursor.Phase == "skipped" {
		// An earlier release could skip a missing source without writing its finished checkpoint.
		return stageDone(ctx, conn, source)
	}
	if progress.Finished() {
		return nil
	}
	fetchCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	stage := func(page models.ContributionPage) error {
		return execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
			return contributions.StageContributionPage(ctx, tx, source.Run.ID, source.RepositoryID, page)
		})
	}
	if source.IsDeleted {
		// Signed tombstones identify one exact comment; repository access is still required.
		if !strings.HasPrefix(source.SourceScope, "comment:") && !strings.HasPrefix(source.SourceScope, "review_comment:") {
			return fmt.Errorf("invalid tombstone source scope %q", source.SourceScope)
		}
		if err := w.repositoryAccess(fetchCtx, source, owner, name); err != nil {
			return w.accessFailure(ctx, conn, source, fetchCtx, err)
		}
		return stage(models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	}
	options := githubcontributions.Options{
		CommitDetail: func(ctx context.Context, sha string) (models.ContributionCommitDetail, bool, error) {
			var detail models.ContributionCommitDetail
			var found bool
			err := execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
				var err error
				detail, found, err = contributions.CommitDetail(ctx, tx, source.InstallationID, source.RepositoryID, sha)
				return err
			})
			return detail, found, err
		},
	}
	err = githubcontributions.CollectSource(fetchCtx, w.GitHub.Installation(source.InstallationID), source.RepositoryID, owner, name,
		progress.Window, progress.Cursor, source.SourceScope, options, stage)
	if _, wrongKind := errors.AsType[*githubcontributions.WrongKindError](err); err == nil || wrongKind {
		return err
	}
	if fetchCtx.Err() != nil && ctx.Err() == nil {
		return river.JobSnooze(time.Second)
	}
	apiErr, ok := errors.AsType[*github.APIError](err)
	gone := ok && (apiErr.Status == http.StatusNotFound || apiErr.Status == http.StatusGone)
	direct := directSourceOperation(source.SourceScope)
	if gone && direct != "" && apiErr.Operation != direct {
		// A nested list is missing; only the object itself can prove that the source is gone.
		if perr := w.sourceObject(fetchCtx, source, owner, name); perr == nil {
			return w.preserveSource(ctx, conn, source, "nested_missing")
		} else if pe, ok := errors.AsType[*github.APIError](perr); ok && pe.Operation == direct &&
			(pe.Status == http.StatusNotFound || pe.Status == http.StatusGone) {
			apiErr = pe
		} else if fetchCtx.Err() != nil && ctx.Err() == nil {
			return river.JobSnooze(time.Second)
		} else {
			return perr
		}
	}
	if gone && direct == apiErr.Operation {
		if err := w.repositoryAccess(fetchCtx, source, owner, name); err != nil {
			return w.accessFailure(ctx, conn, source, fetchCtx, err)
		}
		return stageDone(ctx, conn, source)
	}
	if github.IsKind(err, github.KindNotFound) || github.IsKind(err, github.KindForbidden) || github.IsKind(err, github.KindUnauthorized) {
		return w.preserveSource(ctx, conn, source, sourceFailureCode(err))
	}
	return err
}

// stageDone discards pages emitted before the object disappeared and finishes it empty, in one transaction.
func stageDone(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource) error {
	return execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		if err := contributions.SkipRunRepository(ctx, tx, source.Run.ID, source.RepositoryID); err != nil {
			return err
		}
		return contributions.StageContributionPage(ctx, tx, source.Run.ID, source.RepositoryID,
			models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	})
}

// sourceObject re-reads the source's own issue or pull request.
func (w *Worker) sourceObject(ctx context.Context, source *contributions.DirtySource, owner, name string) error {
	kind, ref, _ := strings.Cut(source.SourceScope, ":")
	path := "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/issues/" + ref
	if kind == "pull" {
		path = "/repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name) + "/pulls/" + ref
	}
	var object struct {
		ID int64 `json:"id"`
	}
	_, err := w.GitHub.GetInstallationPage(ctx, source.InstallationID, path, directSourceOperation(source.SourceScope), &object)
	return err
}

// repositoryAccess verifies repos/get and its stable ID before accepting a source tombstone.
// https://docs.github.com/en/rest/repos/repos#get-a-repository
func (w *Worker) repositoryAccess(ctx context.Context, source *contributions.DirtySource, owner, name string) error {
	var repo models.Repository
	_, err := w.GitHub.GetInstallationPage(ctx, source.InstallationID,
		"/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name), "repos/get", &repo)
	if err != nil {
		return err
	}
	if repo.ID != source.RepositoryID {
		return fmt.Errorf("repository identity changed for %d", source.RepositoryID)
	}
	return nil
}

func directSourceOperation(scope string) string {
	kind, _, _ := strings.Cut(scope, ":")
	switch kind {
	case "pull":
		return "pulls/get"
	case "issue":
		return "issues/get"
	case "comment":
		return "issues/get-comment"
	case "review_comment":
		return "pulls/get-review-comment"
	default:
		return ""
	}
}

func (w *Worker) accessFailure(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, fetchCtx context.Context, err error) error {
	if fetchCtx.Err() != nil && ctx.Err() == nil {
		return river.JobSnooze(time.Second)
	}
	if github.IsKind(err, github.KindNotFound) || github.IsKind(err, github.KindForbidden) || github.IsKind(err, github.KindUnauthorized) {
		return w.preserveSource(ctx, conn, source, sourceFailureCode(err))
	}
	return err
}

// errSourceDeferred reports a source whose failure is already recorded; the drain goes on with the next one.
var errSourceDeferred = errors.New("incremental: source deferred")

// preserveSource keeps published facts, drops unpublished work and backs the source off.
func (w *Worker) preserveSource(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, code string) error {
	if err := execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		return contributions.FailDirtySource(ctx, tx, source, code, false)
	}); err != nil {
		return err
	}
	return errSourceDeferred
}

// sourceFailureCode names a per-source GitHub failure; a missing object is not a missing installation.
func sourceFailureCode(err error) string {
	if github.IsKind(err, github.KindNotFound) {
		return "github_not_found"
	}
	return execution.GitHubFailureCode(err)
}
