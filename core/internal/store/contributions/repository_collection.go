package contributions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// RepositoryCollectionKey identifies one dispatch of an exact tenant, run, and repository.
type RepositoryCollectionKey struct {
	InstallationID int64
	RunID          int64
	RepositoryID   int64
	JobID          int64
}

const dispatchedRepository = `
	FROM contribution_run_repositories rr
	JOIN contribution_runs cr ON cr.id = rr.run_id
	JOIN installations i ON i.github_id = cr.installation_id
	JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
	WHERE rr.run_id = $1 AND rr.repository_id = $2 AND rr.river_job_id = $3 AND cr.installation_id = $4
	AND cr.input_version = $5 AND cr.source_scope IS NULL AND cr.completed_at IS NULL
	AND cr.started_at >= statement_timestamp() - ($6 * interval '1 second')
	AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
	AND rr.dispatch_failed_at IS NULL AND (rr.dispatch_not_before IS NULL OR rr.dispatch_not_before <= statement_timestamp())
	FOR SHARE OF i, r`

// LoadRepositoryCollection resumes only the dispatch currently assigned to this repository.
func LoadRepositoryCollection(ctx context.Context, tx pgx.Tx, key RepositoryCollectionKey) (name, fullName string, progress RunRepository, err error) {
	err = tx.QueryRow(ctx, `SELECT r.name, r.full_name, cr.window_end, rr.commits_since, rr.activity_since,
		rr.phase, rr.next_url, rr.item_id, rr.nested_step, rr.nested_url, rr.nested_state `+dispatchedRepository,
		key.RunID, key.RepositoryID, key.JobID, key.InstallationID, InputVersion, runResumeLimit.Seconds()).
		Scan(&name, &fullName, &progress.Window.Until, &progress.Window.CommitsSince, &progress.Window.ActivitySince,
			&progress.Cursor.Phase, &progress.Cursor.Next, &progress.Cursor.ItemID, &progress.Cursor.NestedStep,
			&progress.Cursor.NestedURL, &progress.Cursor.NestedState)
	return name, fullName, progress, err
}

// LockRepositoryCollection protects a checkpoint write from concurrent revocation or transfer.
func LockRepositoryCollection(ctx context.Context, tx pgx.Tx, key RepositoryCollectionKey) error {
	var valid bool
	return tx.QueryRow(ctx, `SELECT true `+dispatchedRepository,
		key.RunID, key.RepositoryID, key.JobID, key.InstallationID, InputVersion, runResumeLimit.Seconds()).Scan(&valid)
}

// DeferRepositoryCollection yields its slot without losing the cursor. A failure is not retried by the same coordinator.
func DeferRepositoryCollection(ctx context.Context, tx pgx.Tx, key RepositoryCollectionKey, delay time.Duration, failureCode string) error {
	if _, err := tx.Exec(ctx, `UPDATE contribution_run_repositories rr
		SET dispatch_not_before = statement_timestamp() + ($5 * interval '1 second'),
			dispatch_failed_at = CASE WHEN $6 <> '' THEN statement_timestamp() END
		FROM contribution_runs cr WHERE rr.run_id = $1 AND rr.repository_id = $2 AND rr.river_job_id = $3
		AND cr.id = rr.run_id AND cr.installation_id = $4`, key.RunID, key.RepositoryID, key.JobID,
		key.InstallationID, delay.Seconds(), failureCode); err != nil {
		return err
	}
	if failureCode != "" {
		return RecordIngestionFailure(ctx, tx, key.InstallationID, failureCode)
	}
	return nil
}

// RepositoryFailureCooldown is the minimum time before another coordinator can resume a failed collection.
const RepositoryFailureCooldown = time.Minute
