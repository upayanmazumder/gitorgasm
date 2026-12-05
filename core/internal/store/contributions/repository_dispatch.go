package contributions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions/contributionsdb"
)

const liveRepositoryJobStates = `('available', 'pending', 'retryable', 'running', 'scheduled')`

// RepositoryDispatchWindow describes a bounded set of runnable repositories in one open pass.
type RepositoryDispatchWindow struct {
	Repositories []int64
	Live         int
	LiveAt       *time.Time
	Deferred     *time.Time
	Incomplete   bool
}

// PlanRepositoryDispatch preserves existing checkpoint cursors and reuses freed River slots.
// The caller holds the exclusive installation ingestion lock until the dispatch commits.
func PlanRepositoryDispatch(ctx context.Context, tx pgx.Tx, run *ContributionRun, coordinatorID int64, limit int, kind, queueName string) (RepositoryDispatchWindow, error) {
	var window RepositoryDispatchWindow
	if _, err := queries.LockOpenFullRun(ctx, tx, contributionsdb.LockOpenFullRunParams{
		RunID: run.ID, InstallationID: run.InstallationID, InputVersion: InputVersion, ResumeSecs: runResumeLimit.Seconds()}); err != nil {
		return window, err
	}
	// Tombstones are the only scheduler-side reason to drop a repository's staging.
	if err := queries.SkipDeletedRepositories(ctx, tx, contributionsdb.SkipDeletedRepositoriesParams{RunID: run.ID, InstallationID: run.InstallationID}); err != nil {
		return window, err
	}
	// sqlc cannot express: river_job tables are not in the migrations schema.
	tag, err := tx.Exec(ctx, `UPDATE contribution_run_repositories rr
		SET dispatch_failed_at = statement_timestamp(), dispatch_not_before = statement_timestamp() + ($3 * interval '1 second')
		FROM repositories r WHERE rr.run_id = $1 AND r.github_id = rr.repository_id AND r.installation_id = $2
		AND r.deleted_at IS NULL AND rr.phase NOT IN ('done', 'skipped')
		AND rr.river_job_id IS NOT NULL AND rr.dispatch_failed_at IS NULL
		AND NOT EXISTS (SELECT FROM river_job j WHERE j.id = rr.river_job_id
			AND j.state NOT IN ('discarded', 'cancelled'))`, run.ID, run.InstallationID, RepositoryFailureCooldown.Seconds())
	if err != nil {
		return window, err
	}
	if tag.RowsAffected() > 0 {
		if err := RecordIngestionFailure(ctx, tx, run.InstallationID, "internal_error"); err != nil {
			return window, err
		}
	}
	// sqlc cannot express: river_job tables are not in the migrations schema.
	err = tx.QueryRow(ctx, `WITH live AS MATERIALIZED (
		SELECT j.id,
			CASE WHEN j.state IN ('retryable', 'scheduled') THEN j.scheduled_at ELSE statement_timestamp() END AS due
		FROM river_job j WHERE j.kind = $5 AND j.queue = $6 AND j.state IN `+liveRepositoryJobStates+`
			AND j.args @> jsonb_build_object('installation_id', $2::bigint)
	), pending AS MATERIALIZED (
		SELECT r.github_id, r.github_size, rr.river_job_id, rr.dispatch_not_before,
			COALESCE(rr.dispatch_coordinator_id = $3 AND rr.dispatch_failed_at IS NOT NULL, false) AS blocked
		FROM repositories r LEFT JOIN contribution_run_repositories rr
			ON rr.run_id = $1 AND rr.repository_id = r.github_id
		WHERE r.installation_id = $2 AND r.deleted_at IS NULL
			AND (rr.phase IS NULL OR rr.phase NOT IN ('done', 'skipped'))
			AND NOT EXISTS (SELECT FROM live WHERE id = rr.river_job_id)
	)
	SELECT ARRAY(SELECT github_id FROM pending
		WHERE NOT blocked AND (dispatch_not_before IS NULL OR dispatch_not_before <= statement_timestamp())
		ORDER BY (river_job_id IS NOT NULL), CASE WHEN river_job_id IS NULL THEN github_size END NULLS LAST,
			river_job_id, github_id
		LIMIT (SELECT GREATEST(0, $4::bigint - count(*)) FROM live)),
		(SELECT count(*) FROM live), (SELECT min(due) FROM live),
		min(dispatch_not_before) FILTER (WHERE NOT blocked AND dispatch_not_before > statement_timestamp()),
		count(*) > 0
	FROM pending`, run.ID, run.InstallationID, coordinatorID, limit, kind, queueName).
		Scan(&window.Repositories, &window.Live, &window.LiveAt, &window.Deferred, &window.Incomplete)
	return window, err
}

// AssignRepositoryDispatch binds an inserted River job to the exact checkpoint in the same transaction.
func AssignRepositoryDispatch(ctx context.Context, q store.DBTX, run *ContributionRun, repositoryID, coordinatorID, jobID int64) error {
	if _, err := ClaimRunRepository(ctx, q, run, repositoryID); err != nil {
		return err
	}
	affected, err := queries.AssignRepositoryDispatch(ctx, q, contributionsdb.AssignRepositoryDispatchParams{
		RunID: run.ID, RepositoryID: repositoryID, JobID: jobID, CoordinatorID: coordinatorID, InstallationID: run.InstallationID})
	if err == nil && affected != 1 {
		return pgx.ErrNoRows
	}
	return err
}
