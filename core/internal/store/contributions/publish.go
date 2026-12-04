package contributions

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

const publishStatementTimeout = "10min"

var ErrIncomplete = errors.New("contribution run is incomplete")

func lockInputs(ctx context.Context, tx pgx.Tx, installationID int64) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('gitorgasm:scoring_input:' || $1::bigint::text, 0))`, installationID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '`+publishStatementTimeout+`'`)
	return err
}

// PublishContributionRun closes the full pass and advances one final scoring generation.
func PublishContributionRun(ctx context.Context, tx pgx.Tx, runID, installationID int64) (int64, error) {
	window, err := lockFullRun(ctx, tx, runID, installationID)
	if err != nil {
		return 0, err
	}
	var unfinished bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM contribution_run_repositories
		WHERE run_id = $1 AND phase NOT IN ('done', 'skipped'))`, runID).Scan(&unfinished); err != nil {
		return 0, err
	}
	if unfinished {
		return 0, ErrIncomplete
	}
	var complete bool
	if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (
		SELECT 1 FROM repositories r LEFT JOIN contribution_run_repositories rr ON rr.repository_id = r.github_id AND rr.run_id = $1
		WHERE r.installation_id = $2 AND r.deleted_at IS NULL AND (rr.phase IS NULL OR rr.phase <> 'done'))
		AND NOT EXISTS (SELECT 1 FROM contribution_run_repositories WHERE run_id = $1 AND phase = 'skipped')`, runID, installationID).Scan(&complete); err != nil {
		return 0, err
	}
	if _, err := replaceReadyRepositories(ctx, tx, runID, installationID, window, nil); err != nil {
		return 0, err
	}
	var generation int64
	err = tx.QueryRow(ctx, `INSERT INTO scoring_state (installation_id, generation, last_ingested_at, data_as_of, input_version, last_failed_at, last_error)
		VALUES ($1, 1, CASE WHEN $3 THEN $2::timestamptz END, $2, CASE WHEN $3 THEN $4::smallint ELSE 0 END,
		CASE WHEN $3 THEN NULL ELSE now() END, CASE WHEN $3 THEN NULL ELSE 'incomplete_repository_coverage' END)
		ON CONFLICT (installation_id) DO UPDATE SET generation = scoring_state.generation + 1,
		last_ingested_at = CASE WHEN $3 THEN GREATEST(scoring_state.last_ingested_at, EXCLUDED.last_ingested_at) ELSE scoring_state.last_ingested_at END,
		data_as_of = GREATEST(scoring_state.data_as_of, EXCLUDED.data_as_of),
		input_version = CASE WHEN $3 THEN EXCLUDED.input_version ELSE scoring_state.input_version END,
		input_provisional = false, last_failed_at = CASE WHEN $3 THEN NULL ELSE now() END,
		last_error = CASE WHEN $3 THEN NULL ELSE 'incomplete_repository_coverage' END
		RETURNING generation`, installationID, window.until, complete, InputVersion).Scan(&generation)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `UPDATE contribution_runs SET completed_at = now(), repository_publication_finalized = true
		WHERE id = $1 AND installation_id = $2`, runID, installationID)
	return generation, err
}

func insertStaged(ctx context.Context, tx pgx.Tx, runID, installationID int64, repositoryIDs ...int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO contribution_events
		(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
		SELECT $2, s.repository_id, s.event_id, s.user_id, s.user_login, s.kind, s.occurred_at, s.is_bot, s.metadata, s.source_scope
		FROM staged_contributions s JOIN contribution_run_repositories rr
		ON rr.run_id = s.run_id AND rr.repository_id = s.repository_id AND rr.phase = 'done'
		JOIN contribution_runs cr ON cr.id = s.run_id AND cr.installation_id = $2
		JOIN repositories r ON r.github_id = s.repository_id AND r.installation_id = $2
		WHERE s.run_id = $1 AND ($3::bigint[] IS NULL OR s.repository_id = ANY($3::bigint[]))
		ON CONFLICT (installation_id, repository_id, event_id) DO UPDATE SET user_id = EXCLUDED.user_id,
		user_login = EXCLUDED.user_login, kind = EXCLUDED.kind, occurred_at = EXCLUDED.occurred_at,
		is_bot = EXCLUDED.is_bot, metadata = EXCLUDED.metadata, source_scope = EXCLUDED.source_scope`, runID, installationID, repositoryIDs)
	return err
}

func finishRun(ctx context.Context, tx pgx.Tx, runID, installationID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE contribution_runs SET completed_at = now() WHERE id = $1 AND installation_id = $2`, runID, installationID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM staged_contributions WHERE run_id = $1`, runID)
	return err
}

func RecordIngestionFailure(ctx context.Context, q store.DBTX, installationID int64, code string) error {
	_, err := q.Exec(ctx, `INSERT INTO scoring_state (installation_id, last_failed_at, last_error)
		VALUES ($1, now(), left($2, $3))
		ON CONFLICT (installation_id) DO UPDATE SET last_failed_at = EXCLUDED.last_failed_at, last_error = EXCLUDED.last_error`,
		installationID, code, store.MaxErrorText)
	return err
}

func LastIngestion(ctx context.Context, q store.DBTX, installationID int64) (*time.Time, error) {
	var at *time.Time
	err := q.QueryRow(ctx, `SELECT last_ingested_at FROM scoring_state WHERE installation_id = $1`, installationID).Scan(&at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return at, err
}

// ContributionRows is an API-authorized deterministic stream; workers use WorkerContributionRows.
func ContributionRows(ctx context.Context, q store.DBTX, installationID, userID int64) (pgx.Rows, error) {
	return q.Query(ctx, contributionColumns+` JOIN user_installations ui ON ui.installation_id = e.installation_id AND ui.user_id = $2
		WHERE e.installation_id = $1 AND r.deleted_at IS NULL ORDER BY e.occurred_at, e.repository_id, e.event_id`, installationID, userID)
}

// WorkerContributionRows is explicitly tenant-bound and never accepts a user-ID bypass.
func WorkerContributionRows(ctx context.Context, q store.DBTX, installationID int64) (pgx.Rows, error) {
	return q.Query(ctx, contributionColumns+` WHERE e.installation_id = $1 AND r.deleted_at IS NULL
		ORDER BY e.occurred_at, e.repository_id, e.event_id`, installationID)
}

const contributionColumns = `SELECT e.user_id, e.user_login, e.kind, r.full_name, e.occurred_at,
	e.metadata || jsonb_build_object('isBot', e.is_bot)
	FROM contribution_events e JOIN repositories r ON r.github_id = e.repository_id AND r.installation_id = e.installation_id`
