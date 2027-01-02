package incremental

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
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

// collectSource stages one claimed source; retire reports a proven deletion or transfer, to publish empty if the revision is still live.
func (w *Worker) collectSource(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, deadline time.Time) (retire *retirement, err error) {
	var repo tenancy.Repository
	err = execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		var err error
		repo, err = contributions.DirtyRepository(ctx, tx, source.InstallationID, source.RepositoryID)
		return err
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, w.preserveSource(ctx, conn, source, "repository_unavailable")
		}
		return nil, err
	}
	owner, name, ok := strings.Cut(repo.FullName, "/")
	if !ok || owner == "" || name != repo.Name {
		return nil, fmt.Errorf("invalid repository name for %d", repo.GitHubID)
	}
	var progress contributions.RunRepository
	err = execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		var err error
		progress, err = contributions.ClaimRunRepository(ctx, tx, source.Run, source.RepositoryID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if progress.Cursor.Phase == "skipped" {
		// An earlier release skipped a source after an unproven 404; drop that run and read the source again.
		if err := execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
			return contributions.DropDirtyRun(ctx, tx, source)
		}); err != nil {
			return nil, err
		}
		return nil, errSourceDeferred
	}
	if progress.Finished() {
		// An earlier release could finish a run empty on an unproven 404 just before it stopped, so an empty resumed run is read again.
		var staged bool
		if err := execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
			var err error
			if staged, err = contributions.HasStagedRepositoryEvents(ctx, tx, source.Run.ID, source.RepositoryID); err != nil || staged {
				return err
			}
			return contributions.DropDirtyRun(ctx, tx, source)
		}); err != nil {
			return nil, err
		}
		if !staged {
			return nil, errSourceDeferred
		}
		return nil, nil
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
			return nil, fmt.Errorf("invalid tombstone source scope %q", source.SourceScope)
		}
		if _, err := w.repositoryAccess(fetchCtx, source, owner, name); err != nil {
			return nil, w.accessFailure(ctx, conn, source, fetchCtx, err)
		}
		return &retirement{}, nil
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
	_, wrongKind := errors.AsType[*githubcontributions.WrongKindError](err)
	_, unverified := errors.AsType[*githubcontributions.UnverifiedRedirectError](err)
	_, unavailable := errors.AsType[*githubcontributions.RedirectTargetUnavailableError](err)
	_, reassigned := errors.AsType[*githubcontributions.RepositoryReassignedError](err)
	if err == nil || wrongKind || unverified || unavailable || reassigned {
		return nil, err
	}
	if moved, ok := errors.AsType[*githubcontributions.MovedError](err); ok {
		return w.verifyMove(ctx, conn, source, fetchCtx, owner, name, moved)
	}
	if fetchCtx.Err() != nil && ctx.Err() == nil {
		return nil, river.JobSnooze(time.Second)
	}
	if execution.InstallationFailure(err) {
		return nil, err
	}
	if parent, ok := errors.AsType[*githubcontributions.ParentRepositoryError](err); ok {
		if !parent.Moved {
			// Ownership is unknown, so the source's events stay until a later read settles it.
			code := "comment_parent_unverified"
			if strings.HasPrefix(source.SourceScope, "issue:") {
				code = "issue_repository_unverified"
			}
			return nil, w.preserveSource(ctx, conn, source, code)
		}
		if parent.Hidden {
			// As for an issue moved to a place GitHub does not show, the events keep counting until a read shows it.
			return nil, w.preserveSource(ctx, conn, source, "moved_outside_installation")
		}
		// The source now belongs to another repository, verified by ID; this repository no longer has it.
		if _, err := w.repositoryAccess(fetchCtx, source, owner, name); err != nil {
			return nil, w.accessFailure(ctx, conn, source, fetchCtx, err)
		}
		return &retirement{}, nil
	}
	apiErr, ok := errors.AsType[*github.APIError](err)
	if ok && missingStatus(apiErr.Status) && apiErr.Operation != directSourceOperation(source.SourceScope) {
		if !childOperation(source.SourceScope, apiErr.Operation) {
			return nil, w.preserveSource(ctx, conn, source, sourceFailureCode(source.SourceScope, err))
		}
		// A nested list is missing; only the object itself can prove that the source is gone.
		perr := w.sourceObject(fetchCtx, source, owner, name)
		if perr == nil {
			return nil, w.preserveSource(ctx, conn, source, "nested_missing")
		}
		if fetchCtx.Err() != nil && ctx.Err() == nil {
			return nil, river.JobSnooze(time.Second)
		}
		pe, ok := errors.AsType[*github.APIError](perr)
		if execution.InstallationFailure(perr) || !ok || pe.Operation != directSourceOperation(source.SourceScope) || !missingStatus(pe.Status) {
			return nil, perr
		}
		apiErr, err = pe, perr
	}
	if ok && missingStatus(apiErr.Status) {
		if !deletedStatus(source.SourceScope, apiErr.Status) {
			// A 404 can mean a transfer or a missing permission as well as a deletion, so the events stay.
			return nil, w.preserveSource(ctx, conn, source, sourceFailureCode(source.SourceScope, err))
		}
		return w.confirmIssueGone(ctx, conn, source, fetchCtx, owner, name)
	}
	if github.IsKind(err, github.KindNotFound) || github.IsKind(err, github.KindForbidden) || github.IsKind(err, github.KindUnauthorized) {
		return nil, w.preserveSource(ctx, conn, source, sourceFailureCode(source.SourceScope, err))
	}
	return nil, err
}

// goneHold marks a confirmed 410 that waits for a repeat an hour later; gone_unconfirmed, a differing second answer, never counts as one.
const goneHold = "gone_pending"

// confirmIssueGone accepts an issue's 410 as a deletion only if two attempts at least an hour apart each read a second
// 410 between two repository reads that report issues on: issues/get also answers 410 while issues are off, and a
// daily pass reads only recent activity, so events removed by mistake would not come back.
func (w *Worker) confirmIssueGone(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, fetchCtx context.Context, owner, name string) (*retirement, error) {
	// Read before this attempt's answers, so the earlier 410 precedes each of them by at least the hour.
	var held bool
	if err := execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
		var err error
		held, err = contributions.DirtySourceHeldAnHour(ctx, tx, source, goneHold)
		return err
	}); err != nil {
		return nil, err
	}
	issuesOn := func() (bool, error) {
		issues, err := w.repositoryAccess(fetchCtx, source, owner, name)
		if err != nil {
			return false, w.accessFailure(ctx, conn, source, fetchCtx, err)
		}
		if !issues {
			return false, w.preserveSource(ctx, conn, source, "issues_disabled")
		}
		return true, nil
	}
	if on, err := issuesOn(); !on {
		return nil, err
	}
	err := w.sourceObject(fetchCtx, source, owner, name)
	if fetchCtx.Err() != nil && ctx.Err() == nil {
		return nil, river.JobSnooze(time.Second)
	}
	// A 410 joined with a budget or credential failure is the job's failure, not a confirmation.
	if execution.InstallationFailure(err) {
		return nil, err
	}
	if apiErr, ok := errors.AsType[*github.APIError](err); !ok || apiErr.Operation != directSourceOperation(source.SourceScope) || apiErr.Status != http.StatusGone {
		if err == nil || (ok && missingStatus(apiErr.Status)) {
			// The second answer differs from the first, so the events stay and the source is read again later.
			return nil, w.preserveSource(ctx, conn, source, "gone_unconfirmed")
		}
		return nil, err
	}
	if on, err := issuesOn(); !on {
		return nil, err
	}
	if held {
		return &retirement{}, nil
	}
	// The first confirmed 410 keeps the events and asks again in an hour.
	if err := w.settle(ctx, conn, source, func(tx pgx.Tx) (*time.Time, error) {
		return contributions.HoldDirtySource(ctx, tx, source, goneHold)
	}); err != nil {
		return nil, err
	}
	return nil, errSourceDeferred
}

func missingStatus(status int) bool {
	return status == http.StatusNotFound || status == http.StatusGone
}

// deletedStatus reports a deletion if issues are on: issues/get answers 410 for a deleted issue or disabled issues, 404 also for a transfer or no access.
// https://docs.github.com/en/rest/issues/issues#get-an-issue
func deletedStatus(scope string, status int) bool {
	kind, _, _ := strings.Cut(scope, ":")
	return kind == "issue" && status == http.StatusGone
}

// childOperation reports a nested list that the collector reads for the source's own issue or pull request.
func childOperation(scope, operation string) bool {
	kind, _, _ := strings.Cut(scope, ":")
	switch kind {
	case "issue":
		return operation == "issues/list-events-for-timeline"
	case "pull":
		return operation == "pulls/list-reviews" || operation == "issues/list-events-for-timeline"
	default:
		return false
	}
}

// retirement is a proven end of a source. A verified transfer also names the issue's new source, which
// publication queues in the same transaction.
type retirement struct {
	destinationRepositoryID int64
	destinationScope        string
}

// verifyMove accepts GitHub's redirect of an issue to another repository as a transfer only when repos/get
// still proves the source repository. A destination that is a live repository of this same installation is
// queued with the retirement. Any other destination ends the source here only when GitHub shows the issue at its
// Location; otherwise the events stay and the source backs off.
func (w *Worker) verifyMove(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, fetchCtx context.Context,
	owner, name string, moved *githubcontributions.MovedError) (*retirement, error) {
	if _, err := w.repositoryAccess(fetchCtx, source, owner, name); err != nil {
		return nil, w.accessFailure(ctx, conn, source, fetchCtx, err)
	}
	if moved.RepositoryID > 0 && moved.Number > 0 {
		err := execution.WithWorkerConn(ctx, conn, source.InstallationID, func(tx pgx.Tx) error {
			_, err := contributions.DirtyRepository(ctx, tx, source.InstallationID, moved.RepositoryID)
			return err
		})
		if err == nil {
			return &retirement{destinationRepositoryID: moved.RepositoryID, destinationScope: "issue:" + strconv.FormatInt(moved.Number, 10)}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	err := githubcontributions.ConfirmMove(fetchCtx, w.GitHub.Installation(source.InstallationID), source.RepositoryID, moved)
	if fetchCtx.Err() != nil && ctx.Err() == nil {
		return nil, river.JobSnooze(time.Second)
	}
	if _, ok := errors.AsType[*githubcontributions.MoveUnconfirmedError](err); ok {
		// The new place is not confirmed, so the events keep counting until it is.
		return nil, w.preserveSource(ctx, conn, source, "moved_outside_installation")
	}
	if err != nil {
		return nil, err
	}
	return &retirement{}, nil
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

// repositoryAccess verifies repos/get and its stable ID before accepting a deletion; issues reports has_issues, false when absent.
// https://docs.github.com/en/rest/repos/repos#get-a-repository
func (w *Worker) repositoryAccess(ctx context.Context, source *contributions.DirtySource, owner, name string) (issues bool, err error) {
	var repo struct {
		models.Repository
		HasIssues *bool `json:"has_issues"`
	}
	_, err = w.GitHub.GetInstallationPage(ctx, source.InstallationID,
		"/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name), "repos/get", &repo)
	if err != nil {
		return false, err
	}
	if repo.ID != source.RepositoryID {
		return false, fmt.Errorf("repository identity changed for %d", source.RepositoryID)
	}
	return repo.HasIssues != nil && *repo.HasIssues, nil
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
	if execution.InstallationFailure(err) {
		return err
	}
	if github.IsKind(err, github.KindNotFound) || github.IsKind(err, github.KindForbidden) || github.IsKind(err, github.KindUnauthorized) {
		return w.preserveSource(ctx, conn, source, sourceFailureCode(source.SourceScope, err))
	}
	return err
}

// errSourceDeferred reports a source whose failure is already recorded; the drain goes on with the next one.
var errSourceDeferred = errors.New("incremental: source deferred")

// preserveSource keeps published facts, drops unpublished work and backs the source off.
func (w *Worker) preserveSource(ctx context.Context, conn *pgxpool.Conn, source *contributions.DirtySource, code string) error {
	if err := w.fail(ctx, conn, source, code, false); err != nil {
		return err
	}
	return errSourceDeferred
}

// sourceFailureCode names a per-source GitHub failure; a missing object is not a missing installation. An issue's
// github_not_found means that its own issues/get answered 404, which publication may retire it on; a 404 of any other
// read, such as repos/get by the stored name, leaves where the issue is unknown.
func sourceFailureCode(scope string, err error) string {
	if github.IsKind(err, github.KindNotFound) {
		if apiErr, ok := errors.AsType[*github.APIError](err); strings.HasPrefix(scope, "issue:") && (!ok || apiErr.Operation != "issues/get") {
			return "issue_repository_unverified"
		}
		return "github_not_found"
	}
	return execution.GitHubFailureCode(err)
}

// queueDestination marks a transferred issue dirty in its live repository of this installation and wakes the drain for it.
// A destination that left the installation since verifyMove fails the transaction, so the retirement rolls back.
func (w *Worker) queueDestination(ctx context.Context, client *river.Client[pgx.Tx], tx pgx.Tx, id int64, retire *retirement) error {
	now := w.Now().UTC()
	if err := contributions.MarkDirtySource(ctx, tx, id, retire.destinationRepositoryID, retire.destinationScope, now, false, false); err != nil {
		return err
	}
	return w.wakeBy(ctx, client, tx, id, now)
}
