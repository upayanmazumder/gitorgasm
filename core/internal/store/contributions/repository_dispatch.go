package contributions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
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
	var valid bool
	err := tx.QueryRow(ctx, `SELECT true FROM contribution_runs cr
		JOIN installations i ON i.github_id = cr.installation_id
		WHERE cr.id = $1 AND cr.installation_id = $2 AND cr.input_version = $3
		AND cr.source_scope IS NULL AND cr.completed_at IS NULL
		AND cr.started_at >= statement_timestamp() - ($4 * interval '1 second')
		AND i.deleted_at IS NULL AND i.suspended_at IS NULL FOR SHARE OF i`,
		run.ID, run.InstallationID, InputVersion, runResumeLimit.Seconds()).Scan(&valid)
	if err != nil {
		return window, err
	}
	// Tombstones are the only scheduler-side reason to drop a repository's staging.
	if _, err := tx.Exec(ctx, `WITH gone AS (
		UPDATE contribution_run_repositories rr SET phase = 'skipped', next_url = '', item_id = '',
			nested_step = '', nested_url = '', nested_state = '{}', completed_scopes = '{}', completed_kinds = '{}',
			dispatch_not_before = NULL, dispatch_failed_at = NULL
		FROM repositories r WHERE rr.run_id = $1 AND r.github_id = rr.repository_id
			AND r.installation_id = $2 AND r.deleted_at IS NOT NULL AND rr.phase NOT IN ('done', 'skipped')
		RETURNING rr.repository_id
	) DELETE FROM staged_contributions s USING gone WHERE s.run_id = $1 AND s.repository_id = gone.repository_id`,
		run.ID, run.InstallationID); err != nil {
		return window, err
	}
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
	tag, err := q.Exec(ctx, `UPDATE contribution_run_repositories rr
		SET river_job_id = $3, dispatch_coordinator_id = $4, dispatch_not_before = NULL, dispatch_failed_at = NULL,
			collection_started_at = COALESCE(rr.collection_started_at, rr.checkpoint_at, statement_timestamp())
		FROM contribution_runs cr, repositories r
		WHERE rr.run_id = $1 AND rr.repository_id = $2 AND cr.id = rr.run_id AND cr.installation_id = $5
		AND rr.phase NOT IN ('done', 'skipped') AND r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
		AND cr.source_scope IS NULL AND cr.completed_at IS NULL
		AND r.deleted_at IS NULL`, run.ID, repositoryID, jobID, coordinatorID, run.InstallationID)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}
