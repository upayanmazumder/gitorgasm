package tenancy

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

// SettleSyncRequest clears the request marker of a refresh that a recent sync already covers. Left
// set, it would read as an interrupted sync.
func SettleSyncRequest(ctx context.Context, q store.DBTX, installationID int64) error {
	return queries.SettleSyncRequest(ctx, q, installationID)
}

// nextSyncAt is when a refresh may run after a clean sync success, or nil when it may run now. The
// gap counts from the success and from the latest full collection, so a collection that started
// late still keeps the next one a full gap away.
func nextSyncAt(succeeded, collected *time.Time, now time.Time) *time.Time {
	if succeeded == nil {
		return nil
	}
	next := succeeded.Add(store.SyncGap)
	if collected != nil {
		if end := collected.Add(store.SyncGap); end.After(next) {
			next = end
		}
	}
	if !next.After(now) {
		return nil
	}
	return &next
}

// RefreshGapUntil reports when a refresh sync of the installation may next run, for workers. It is nil
// when one may run now: the last attempt failed, no full collection ever finished, or the last one used
// an older input version, which only a new collection can rebuild. ownRequest says that a request
// marker newer than the last finish belongs to the refresh asking, as it does inside the sync worker.
// Otherwise such a marker means an interrupted sync, which is due again.
func RefreshGapUntil(ctx context.Context, q store.DBTX, installationID int64, inputVersion int, ownRequest bool) (*time.Time, error) {
	var succeeded, collected *time.Time
	var collectedVersion *int16
	var now time.Time
	interrupted := "AND NOT (s.requested_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.requested_at > s.last_finished_at))"
	if ownRequest {
		interrupted = ""
	}
	// sqlc cannot express: the latest collection comes from a lateral subquery of another store.
	err := q.QueryRow(ctx, `SELECT s.last_succeeded_at, c.window_end, c.input_version, now()
		FROM installations i
		JOIN sync_state s ON s.installation_id = i.github_id
		LEFT JOIN LATERAL (SELECT window_end, input_version FROM contribution_runs
			WHERE installation_id = i.github_id AND source_scope IS NULL AND completed_at IS NOT NULL
			ORDER BY window_end DESC LIMIT 1) c ON true
		WHERE i.github_id = $1 AND s.last_succeeded_at IS NOT NULL AND s.last_error_code IS NULL
			AND NOT (s.last_started_at IS NOT NULL AND (s.last_finished_at IS NULL OR s.last_started_at > s.last_finished_at)) `+interrupted,
		installationID).Scan(&succeeded, &collected, &collectedVersion, &now)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil || collected == nil || collectedVersion == nil || int(*collectedVersion) < inputVersion {
		return nil, err
	}
	return nextSyncAt(succeeded, collected, now), nil
}

// SyncRequested is committed with the matching River job insertion.
func SyncRequested(ctx context.Context, q store.DBTX, installationID int64) error {
	return queries.RequestSync(ctx, q, installationID)
}

// LiveSyncJobID returns the oldest sync_installation job that has not finished, so a new request
// can join it instead of queuing a second pass behind it.
func LiveSyncJobID(ctx context.Context, q store.DBTX, installationID int64) (int64, bool, error) {
	var id int64
	// sqlc cannot express: river_job is not in the migrations schema.
	err := q.QueryRow(ctx, `SELECT id FROM river_job WHERE kind = 'sync_installation'
		AND args->>'installation_id' = $1::bigint::text
		AND state IN ('available', 'pending', 'retryable', 'scheduled', 'running') ORDER BY id LIMIT 1`, installationID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

type SyncStatus struct {
	State            string     `json:"state"`
	RequestedAt      *time.Time `json:"requested_at"`
	StartedAt        *time.Time `json:"started_at"`
	FinishedAt       *time.Time `json:"finished_at"`
	SucceededAt      *time.Time `json:"succeeded_at"`
	RepositoriesSeen int        `json:"repositories_seen"`
	Error            *string    `json:"error"`
	// NextSyncAt is when a sync may be requested again: store.SyncGap after the last success, or after
	// the latest full collection if that came later. It is set only while the last attempt succeeded,
	// so a failed sync can be retried at once.
	NextSyncAt *time.Time `json:"next_sync_at"`
}

// GetSyncStatus projects abandoned attempts as failed without repairing state on GET.
func GetSyncStatus(ctx context.Context, q store.DBTX, userID, installationID int64) (SyncStatus, error) {
	var out SyncStatus
	// sqlc cannot express: joins river_job, which is not in the migrations schema
	var dbNow time.Time
	var collected *time.Time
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
		, now(), (SELECT max(c.window_end) FROM contribution_runs c
			WHERE c.installation_id = i.github_id AND c.source_scope IS NULL AND c.completed_at IS NOT NULL)
		FROM installations i JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $1
		LEFT JOIN sync_state s ON s.installation_id = i.github_id
		CROSS JOIN LATERAL (SELECT
			COALESCE(bool_or(j.state = 'running' AND j.attempted_at >= now() - interval '30 minutes'), false) AS running,
			COALESCE(bool_or(j.state IN ('available', 'pending', 'retryable', 'scheduled')), false) AS queued
			FROM river_job j WHERE j.kind = 'sync_installation'
			AND j.args->>'installation_id' = i.github_id::text
			AND j.state IN ('available', 'pending', 'retryable', 'scheduled', 'running')) jobs
		WHERE i.github_id = $2 AND i.deleted_at IS NULL`, userID, installationID).
		Scan(&out.State, &out.RequestedAt, &out.StartedAt, &out.FinishedAt, &out.SucceededAt, &out.RepositoriesSeen, &out.Error, &dbNow, &collected)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, store.ErrNotFound
	}
	if err == nil && out.State == "succeeded" {
		out.NextSyncAt = nextSyncAt(out.SucceededAt, collected, dbNow)
	}
	return out, err
}
