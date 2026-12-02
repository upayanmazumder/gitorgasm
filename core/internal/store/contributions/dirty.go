package contributions

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// DirtySource captures one immutable claimed revision while newer deliveries remain pending.
type DirtySource struct {
	InstallationID int64
	RepositoryID   int64
	SourceScope    string
	Revision       int64
	IsDeleted      bool
	FullHistory    bool
	Run            *ContributionRun
}

// MarkDirtySource accepts only an active installation's live repository.
// Force-push intent remains sticky until the final matching revision is acknowledged.
func MarkDirtySource(ctx context.Context, q store.DBTX, installationID, repositoryID int64, scope string, eventTime time.Time, isDeleted, fullHistory bool) error {
	tag, err := q.Exec(ctx, `INSERT INTO contribution_dirty_sources
		(installation_id, repository_id, source_scope, event_time, is_deleted, full_history)
		SELECT i.github_id, r.github_id, $3, $4, $5, $6 FROM installations i JOIN repositories r ON r.installation_id = i.github_id
		WHERE i.github_id = $1 AND r.github_id = $2 AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
		ON CONFLICT (installation_id, repository_id, source_scope) DO UPDATE SET revision = contribution_dirty_sources.revision + 1,
		requested_at = now(), event_time = GREATEST(contribution_dirty_sources.event_time, EXCLUDED.event_time),
		is_deleted = CASE WHEN EXCLUDED.event_time >= contribution_dirty_sources.event_time THEN EXCLUDED.is_deleted ELSE contribution_dirty_sources.is_deleted END,
		full_history = contribution_dirty_sources.full_history OR EXCLUDED.full_history`,
		installationID, repositoryID, scope, eventTime, isDeleted, fullHistory)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

// DirtyRepository looks up a live owned repository without exposing an API authorization bypass.
func DirtyRepository(ctx context.Context, q store.DBTX, installationID, repositoryID int64) (tenancy.Repository, error) {
	var r tenancy.Repository
	err := q.QueryRow(ctx, `SELECT r.github_id, r.name, r.full_name, r.description, r.private, r.fork, r.archived,
		r.visibility, r.default_branch, r.language, r.stargazers, r.pushed_at, r.synced_at
		FROM repositories r JOIN installations i ON i.github_id = r.installation_id
		WHERE r.installation_id = $1 AND r.github_id = $2 AND r.deleted_at IS NULL AND i.deleted_at IS NULL AND i.suspended_at IS NULL`,
		installationID, repositoryID).Scan(&r.GitHubID, &r.Name, &r.FullName, &r.Description, &r.Private, &r.Fork, &r.Archived,
		&r.Visibility, &r.DefaultBranch, &r.Language, &r.Stargazers, &r.PushedAt, &r.SyncedAt)
	return r, err
}

// ClaimDirtySource resumes staged work first, fixing the source window and revision at creation.
func ClaimDirtySource(ctx context.Context, tx pgx.Tx, installationID int64, now time.Time) (*DirtySource, error) {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:dirty_claim:' || $1::bigint::text, 0))`, installationID); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM contribution_runs cr WHERE cr.installation_id = $1 AND cr.source_scope IS NOT NULL
		AND cr.completed_at IS NULL AND (cr.input_version <> $2 OR cr.started_at < $3
		OR EXISTS (SELECT 1 FROM repositories r WHERE r.github_id = cr.source_repository_id AND r.installation_id = $1 AND r.deleted_at IS NOT NULL))`,
		installationID, InputVersion, now.Add(-runResumeLimit)); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM contribution_dirty_sources d USING repositories r
		WHERE d.installation_id = $1 AND r.installation_id = $1 AND d.repository_id = r.github_id AND r.deleted_at IS NOT NULL`, installationID); err != nil {
		return nil, err
	}
	d := &DirtySource{InstallationID: installationID, Run: &ContributionRun{InstallationID: installationID, InputVersion: InputVersion}}
	err := tx.QueryRow(ctx, `SELECT cr.id, cr.source_repository_id, cr.source_scope, cr.dirty_revision, cr.source_deleted, cr.full_history, cr.window_end
		FROM contribution_runs cr JOIN installations i ON i.github_id = cr.installation_id
		WHERE cr.installation_id = $1 AND cr.source_scope IS NOT NULL AND cr.completed_at IS NULL
		AND i.deleted_at IS NULL AND i.suspended_at IS NULL ORDER BY cr.id LIMIT 1 FOR UPDATE OF cr`, installationID).
		Scan(&d.Run.ID, &d.RepositoryID, &d.SourceScope, &d.Revision, &d.IsDeleted, &d.FullHistory, &d.Run.WindowEnd)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT d.repository_id, d.source_scope, d.revision, d.is_deleted, d.full_history
		FROM contribution_dirty_sources d JOIN installations i ON i.github_id = d.installation_id
		JOIN repositories r ON r.github_id = d.repository_id AND r.installation_id = d.installation_id
		WHERE d.installation_id = $1 AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL
		ORDER BY d.requested_at, d.repository_id, d.source_scope LIMIT 1 FOR UPDATE OF d`, installationID).
			Scan(&d.RepositoryID, &d.SourceScope, &d.Revision, &d.IsDeleted, &d.FullHistory)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		d.Run.WindowEnd = now
		err = tx.QueryRow(ctx, `INSERT INTO contribution_runs
		(installation_id, window_end, input_version, full_history, source_repository_id, source_scope, dirty_revision, source_deleted)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`, installationID, now, InputVersion,
			d.FullHistory, d.RepositoryID, d.SourceScope, d.Revision, d.IsDeleted).Scan(&d.Run.ID)
	}
	if err != nil {
		return nil, err
	}
	d.Run.SourceScope, d.Run.RepositoryID, d.Run.FullHistory = d.SourceScope, d.RepositoryID, d.FullHistory
	return d, nil
}

// PublishDirtySource replaces the completely read source, then acknowledges only its claimed revision.
// The caller must insert scoring in this same transaction.
func PublishDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource) (int64, error) {
	if err := lockInputs(ctx, tx, d.InstallationID); err != nil {
		return 0, err
	}
	var until time.Time
	var since time.Time
	var fullHistory bool
	err := tx.QueryRow(ctx, `SELECT cr.window_end, rr.commits_since, cr.full_history FROM contribution_runs cr
		JOIN contribution_run_repositories rr ON rr.run_id = cr.id AND rr.repository_id = cr.source_repository_id
		JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = cr.installation_id
		JOIN installations i ON i.github_id = cr.installation_id
		WHERE cr.id = $1 AND cr.installation_id = $2 AND cr.source_repository_id = $3 AND cr.source_scope = $4
		AND cr.dirty_revision = $5 AND cr.completed_at IS NULL AND cr.input_version = $6 AND rr.phase = 'done'
		AND i.deleted_at IS NULL AND i.suspended_at IS NULL AND r.deleted_at IS NULL FOR UPDATE OF cr`,
		d.Run.ID, d.InstallationID, d.RepositoryID, d.SourceScope, d.Revision, InputVersion).Scan(&until, &since, &fullHistory)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM contribution_events WHERE installation_id = $1 AND repository_id = $2
		AND ((source_scope = $3 AND $3 <> 'commits') OR ($3 = 'commits' AND kind = 'commit'
		AND ($4 OR (occurred_at >= $5 AND occurred_at < $6))))`,
		d.InstallationID, d.RepositoryID, d.SourceScope, fullHistory, since, until); err != nil {
		return 0, err
	}
	if err := insertStaged(ctx, tx, d.Run.ID, d.InstallationID); err != nil {
		return 0, err
	}
	if err := analytics.RebuildRepositories(ctx, tx, d.InstallationID, []int64{d.RepositoryID}); err != nil {
		return 0, err
	}
	var generation int64
	err = tx.QueryRow(ctx, `INSERT INTO scoring_state (installation_id, generation, data_as_of) VALUES ($1, 1, $2)
		ON CONFLICT (installation_id) DO UPDATE SET generation = scoring_state.generation + 1,
		data_as_of = GREATEST(scoring_state.data_as_of, EXCLUDED.data_as_of) RETURNING generation`, d.InstallationID, until).Scan(&generation)
	if err != nil {
		return 0, err
	}
	if err := finishRun(ctx, tx, d.Run.ID, d.InstallationID); err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM contribution_dirty_sources WHERE installation_id = $1 AND repository_id = $2
		AND source_scope = $3 AND revision = $4`, d.InstallationID, d.RepositoryID, d.SourceScope, d.Revision)
	return generation, err
}

// SkipDirtySource abandons unpublished work only; inaccessible source history remains dirty.
func SkipDirtySource(ctx context.Context, tx pgx.Tx, d *DirtySource) error {
	_, err := tx.Exec(ctx, `DELETE FROM contribution_runs WHERE id = $1 AND installation_id = $2
		AND source_repository_id = $3 AND source_scope = $4 AND dirty_revision = $5 AND completed_at IS NULL`,
		d.Run.ID, d.InstallationID, d.RepositoryID, d.SourceScope, d.Revision)
	return err
}
