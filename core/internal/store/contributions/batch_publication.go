package contributions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
)

type publicationWindow struct {
	until       time.Time
	fullHistory bool
}

func lockFullRun(ctx context.Context, tx pgx.Tx, runID, installationID int64) (publicationWindow, error) {
	var w publicationWindow
	if err := lockInputs(ctx, tx, installationID); err != nil {
		return w, err
	}
	var version int
	err := tx.QueryRow(ctx, `SELECT window_end, full_history, input_version FROM contribution_runs
		WHERE id = $1 AND installation_id = $2 AND source_scope IS NULL AND completed_at IS NULL FOR UPDATE`, runID, installationID).
		Scan(&w.until, &w.fullHistory, &version)
	if err == nil && version != InputVersion {
		err = ErrIncomplete
	}
	return w, err
}

// PublishContributionBatch publishes up to limit finished repositories before selecting the scoring bucket.
// If a bucket is returned, insert that bucket's provisional score job before committing.
func PublishContributionBatch(ctx context.Context, tx pgx.Tx, runID, installationID int64, nextBucket func() time.Time, limit int) (int, *time.Time, error) {
	window, err := lockFullRun(ctx, tx, runID, installationID)
	if err != nil {
		return 0, nil, err
	}
	published, err := replaceReadyRepositories(ctx, tx, runID, installationID, window, &limit)
	if err != nil || published == 0 {
		return published, nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, data_as_of, input_provisional)
		VALUES ($1, 1, $2, true)
		ON CONFLICT (installation_id) DO UPDATE SET generation = scoring_state.generation + 1,
		data_as_of = GREATEST(scoring_state.data_as_of, EXCLUDED.data_as_of), input_provisional = true`, installationID, window.until); err != nil {
		return 0, nil, err
	}
	// A scorer may have read the previous generation while replacement was running.
	// Select only after the generation update holds the scoring row lock.
	bucket := nextBucket()
	tag, err := tx.Exec(ctx, `UPDATE scoring_state SET provisional_bucket = $2 WHERE installation_id = $1
		AND (provisional_bucket IS NULL OR provisional_bucket < $2)`, installationID, bucket)
	if err != nil || tag.RowsAffected() == 0 {
		return published, nil, err
	}
	return published, &bucket, nil
}

func replaceReadyRepositories(ctx context.Context, tx pgx.Tx, runID, installationID int64, window publicationWindow, limit *int) (int, error) {
	rows, err := tx.Query(ctx, `SELECT rr.repository_id FROM contribution_run_repositories rr
		JOIN repositories r ON r.github_id = rr.repository_id AND r.installation_id = $2
		WHERE rr.run_id = $1 AND rr.phase = 'done' AND rr.published_at IS NULL
		ORDER BY rr.repository_id LIMIT $3 FOR UPDATE OF rr`, runID, installationID, limit)
	if err != nil {
		return 0, err
	}
	repositories, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(repositories) == 0 {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM contribution_events e USING contribution_run_repositories rr
		WHERE rr.run_id = $1 AND e.installation_id = $2 AND e.repository_id = rr.repository_id
		AND rr.repository_id = ANY($5::bigint[])
		AND ($4 OR (e.kind = 'commit' AND e.occurred_at >= rr.commits_since AND e.occurred_at < $3)
		     OR e.source_scope = ANY(rr.completed_scopes) OR e.kind = ANY(rr.completed_kinds))`,
		runID, installationID, window.until, window.fullHistory, repositories); err != nil {
		return 0, err
	}
	if err := insertStaged(ctx, tx, runID, installationID, repositories...); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO repository_ingest_state (repository_id, ingested_until)
		SELECT repository_id, $2 FROM unnest($1::bigint[]) AS repo(repository_id)
		ON CONFLICT (repository_id) DO UPDATE SET ingested_until = GREATEST(repository_ingest_state.ingested_until, EXCLUDED.ingested_until)`,
		repositories, window.until); err != nil {
		return 0, err
	}
	if err := analytics.RebuildRepositories(ctx, tx, installationID, repositories); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE contribution_run_repositories SET published_at = clock_timestamp()
		WHERE run_id = $1 AND repository_id = ANY($2::bigint[])`, runID, repositories); err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `DELETE FROM staged_contributions WHERE run_id = $1 AND repository_id = ANY($2::bigint[])`, runID, repositories)
	return len(repositories), err
}
