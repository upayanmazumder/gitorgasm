package tenancy

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// SyncRequested is committed with the matching River job insertion.
func SyncRequested(ctx context.Context, q store.DBTX, installationID int64) error {
	_, err := q.Exec(ctx, `INSERT INTO sync_state (installation_id, requested_at) VALUES ($1, now())
		ON CONFLICT (installation_id) DO UPDATE SET requested_at = EXCLUDED.requested_at`, installationID)
	return err
}

type SyncStatus struct {
	State            string     `json:"state"`
	RequestedAt      *time.Time `json:"requested_at"`
	StartedAt        *time.Time `json:"started_at"`
	FinishedAt       *time.Time `json:"finished_at"`
	SucceededAt      *time.Time `json:"succeeded_at"`
	RepositoriesSeen int        `json:"repositories_seen"`
	Error            *string    `json:"error"`
}

// GetSyncStatus projects abandoned attempts as failed without repairing state on GET.
func GetSyncStatus(ctx context.Context, q store.DBTX, userID, installationID int64) (SyncStatus, error) {
	var out SyncStatus
	err := q.QueryRow(ctx, `SELECT
		CASE WHEN jobs.running THEN 'running' WHEN jobs.queued THEN 'queued'
			WHEN (s.last_started_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.last_started_at > s.last_finished_at))
				OR (s.requested_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.requested_at > s.last_finished_at)) THEN 'failed'
			WHEN s.last_error_code IS NOT NULL THEN 'failed'
			WHEN s.last_succeeded_at IS NOT NULL THEN 'succeeded'
			WHEN s.last_started_at IS NOT NULL THEN 'failed' ELSE 'never' END,
		s.requested_at, s.last_started_at, s.last_finished_at, s.last_succeeded_at, COALESCE(s.repositories_seen, 0),
		CASE WHEN NOT jobs.running AND NOT jobs.queued AND (
			(s.last_started_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.last_started_at > s.last_finished_at))
			OR (s.requested_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.requested_at > s.last_finished_at)))
			THEN 'interrupted' ELSE s.last_error_code END
		FROM installations i JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $1
		LEFT JOIN sync_state s ON s.installation_id = i.github_id
		CROSS JOIN LATERAL (SELECT
			COALESCE(bool_or(j.state = 'running' AND j.attempted_at >= now() - interval '30 minutes'), false) AS running,
			COALESCE(bool_or(j.state IN ('available', 'pending', 'retryable', 'scheduled')), false) AS queued
			FROM river_job j WHERE j.kind = 'sync_installation'
			AND j.args->>'installation_id' = i.github_id::text
			AND j.state IN ('available', 'pending', 'retryable', 'scheduled', 'running')) jobs
		WHERE i.github_id = $2 AND i.deleted_at IS NULL`, userID, installationID).
		Scan(&out.State, &out.RequestedAt, &out.StartedAt, &out.FinishedAt, &out.SucceededAt, &out.RepositoriesSeen, &out.Error)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, store.ErrNotFound
	}
	return out, err
}
