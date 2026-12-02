package ingest

import (
	"context"
	"fmt"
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

// ingestRepository stages pages and skips vanished repositories without deleting stored events.
func (w *Worker) ingestRepository(ctx context.Context, conn *pgxpool.Conn, id int64, run *contributions.ContributionRun, repo tenancy.Repository, deadline time.Time) error {
	var progress contributions.RunRepository
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		progress, err = contributions.ClaimRunRepository(ctx, tx, run, repo.GitHubID)
		return err
	})
	if err != nil || progress.Finished() {
		return err
	}
	owner, name, ok := strings.Cut(repo.FullName, "/")
	if !ok || owner == "" || name != repo.Name {
		return fmt.Errorf("invalid repository name for %d", repo.GitHubID)
	}
	fetchCtx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	options := githubcontributions.Options{
		CommitDetail: func(ctx context.Context, sha string) (models.ContributionCommitDetail, bool, error) {
			var detail models.ContributionCommitDetail
			var found bool
			err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
				var err error
				detail, found, err = contributions.CommitDetail(ctx, tx, id, repo.GitHubID, sha)
				return err
			})
			return detail, found, err
		},
	}
	err = githubcontributions.Collect(fetchCtx, w.GitHub, id, repo.GitHubID, owner, name, progress.Window, progress.Cursor, options,
		func(page models.ContributionPage) error {
			return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
				return contributions.StageContributionPage(ctx, tx, run.ID, repo.GitHubID, page)
			})
		})
	switch {
	case err == nil:
		return nil
	case fetchCtx.Err() != nil && ctx.Err() == nil:
		return river.JobSnooze(time.Second) // Attempt budget spent; staged pages are kept.
	case github.IsKind(err, github.KindNotFound):
		return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			return contributions.SkipRunRepository(ctx, tx, run.ID, repo.GitHubID)
		})
	default:
		return execution.RetryDecision(err)
	}
}
