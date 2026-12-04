package scores

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
)

var ErrStaleGeneration = errors.New("scoring generation changed")

// MaxQuerySnapshots bounds cached custom queries per installation and generation.
const MaxQuerySnapshots = 200

type ScoringState struct {
	Generation       int64      `json:"generation"`
	ScoredGeneration int64      `json:"scored_generation"`
	LastIngestedAt   *time.Time `json:"last_ingested_at"`
	LastScoredAt     *time.Time `json:"last_scored_at"`
	IngestionFailed  bool       `json:"ingestion_failed"`
	InputVersion     int16      `json:"input_version"`
	DataAsOf         *time.Time `json:"data_as_of"`
	PendingWork      bool       `json:"pending_work"`
	InputProvisional bool       `json:"-"`
}

func GetScoringState(ctx context.Context, q store.DBTX, installationID, userID int64) (ScoringState, error) {
	return scanScoringState(q.QueryRow(ctx, scoringStateSelect+`
		JOIN user_installations ui ON ui.installation_id = i.github_id AND ui.user_id = $2
		WHERE i.github_id = $1 AND i.deleted_at IS NULL`, installationID, userID))
}

// WorkerScoringState reads only the installation bound by the actual worker login.
func WorkerScoringState(ctx context.Context, q store.DBTX, installationID int64) (ScoringState, error) {
	return scanScoringState(q.QueryRow(ctx, scoringStateSelect+`
		WHERE i.github_id = $1 AND i.deleted_at IS NULL`, installationID))
}

// WorkerUnpublishedGeneration returns zero unless a final generation needs scoring.
func WorkerUnpublishedGeneration(ctx context.Context, q store.DBTX, installationID int64) (int64, error) {
	var generation int64
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT generation FROM scoring_state
		WHERE installation_id = $1 AND generation > scored_generation AND NOT input_provisional), 0)`, installationID).Scan(&generation)
	return generation, err
}

const scoringStateSelect = `SELECT COALESCE(state.generation, 0), COALESCE(state.scored_generation, 0),
	state.last_ingested_at, state.last_scored_at, state.last_failed_at IS NOT NULL,
	COALESCE(state.input_version, 0), state.data_as_of,
	EXISTS (SELECT FROM contribution_runs cr WHERE cr.installation_id = i.github_id AND cr.completed_at IS NULL)
	    OR EXISTS (SELECT FROM contribution_dirty_sources ds WHERE ds.installation_id = i.github_id),
	COALESCE(state.input_provisional, false)
	FROM installations i
	LEFT JOIN scoring_state state ON state.installation_id = i.github_id`

func scanScoringState(row pgx.Row) (ScoringState, error) {
	var s ScoringState
	err := row.Scan(&s.Generation, &s.ScoredGeneration, &s.LastIngestedAt, &s.LastScoredAt, &s.IngestionFailed,
		&s.InputVersion, &s.DataAsOf, &s.PendingWork, &s.InputProvisional)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, store.ErrNotFound
	}
	return s, err
}

func StoreSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation, userID int64, queryKey string, result json.RawMessage, markScored bool) error {
	row := tx.QueryRow(ctx, `SELECT state.generation FROM scoring_state state
		JOIN user_installations ui ON ui.installation_id = state.installation_id AND ui.user_id = $2
		WHERE state.installation_id = $1 FOR UPDATE OF state`, installationID, userID)
	return storeSnapshot(ctx, tx, row, installationID, generation, queryKey, result, markScored)
}

// StoreWorkerSnapshot publishes the bound worker's generation with the same CAS fence.
func StoreWorkerSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation int64, queryKey string, result json.RawMessage, markScored bool) error {
	row := tx.QueryRow(ctx, `SELECT generation FROM scoring_state WHERE installation_id = $1 FOR UPDATE`, installationID)
	return storeSnapshot(ctx, tx, row, installationID, generation, queryKey, result, markScored)
}

// ReserveWorkerProvisionalScore reserves one calculation slot across worker replicas.
// A nonzero retry delay means the same job can try again in the next slot.
func ReserveWorkerProvisionalScore(ctx context.Context, tx pgx.Tx, installationID int64, bucket, now time.Time) (bool, time.Duration, error) {
	var newest, claimedUntil *time.Time
	err := tx.QueryRow(ctx, `SELECT provisional_bucket, provisional_claimed_until FROM scoring_state
		WHERE installation_id = $1 AND input_provisional AND generation > scored_generation FOR UPDATE`, installationID).
		Scan(&newest, &claimedUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, 0, nil
	}
	if err != nil {
		return false, 0, err
	}
	slotEnd := queue.ProvisionalScoreBucketEnd(now)
	// The latest due bucket can run while the current one is still collecting.
	if newest == nil || bucket.After(*newest) ||
		(bucket.Before(*newest) && !queue.ProvisionalScoreBucketEnd(bucket).Equal(slotEnd)) {
		return false, 0, nil
	}
	if bucket.After(now) {
		return false, bucket.Sub(now), nil
	}
	if claimedUntil != nil && claimedUntil.After(now) {
		return false, claimedUntil.Sub(now), nil
	}
	_, err = tx.Exec(ctx, `UPDATE scoring_state SET provisional_claimed_until = $2 WHERE installation_id = $1`, installationID, slotEnd)
	return err == nil, 0, err
}

// StoreWorkerProvisionalSnapshot may advance the displayed generation without
// waiting for ingestion to stop, but never replaces an equally new or newer result.
func StoreWorkerProvisionalSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation int64, asOf time.Time, result json.RawMessage) error {
	var eligible int
	err := tx.QueryRow(ctx, `SELECT 1 FROM scoring_state
		WHERE installation_id = $1 AND scored_generation < $2 AND generation >= $2 FOR UPDATE`, installationID, generation).Scan(&eligible)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrStaleGeneration
	}
	if err != nil {
		return err
	}
	return writeSnapshot(ctx, tx, installationID, generation, "default", result, true, &asOf)
}

func storeSnapshot(ctx context.Context, tx pgx.Tx, row pgx.Row, installationID, generation int64, queryKey string, result json.RawMessage, markScored bool) error {
	var current int64
	err := row.Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return store.ErrNotFound
	}
	if err != nil {
		return err
	}
	if current != generation {
		return ErrStaleGeneration
	}
	return writeSnapshot(ctx, tx, installationID, generation, queryKey, result, markScored, nil)
}

func writeSnapshot(ctx context.Context, tx pgx.Tx, installationID, generation int64, queryKey string, result json.RawMessage, markScored bool, provisionalAsOf *time.Time) error {
	if _, err := tx.Exec(ctx, `INSERT INTO score_snapshots (installation_id, generation, query_key, result, provisional, data_as_of)
		VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (installation_id, generation, query_key)
		DO UPDATE SET result = EXCLUDED.result, created_at = now(), provisional = EXCLUDED.provisional, data_as_of = EXCLUDED.data_as_of`,
		installationID, generation, queryKey, result, provisionalAsOf != nil, provisionalAsOf); err != nil {
		return err
	}
	if markScored {
		if _, err := tx.Exec(ctx, `UPDATE scoring_state SET scored_generation = $2, last_scored_at = now()
			WHERE installation_id = $1`, installationID, generation); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM score_snapshots WHERE installation_id = $1 AND generation < $2`, installationID, generation)
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM score_snapshots WHERE installation_id = $1 AND generation = $2
		AND query_key <> 'default' AND query_key NOT IN (
		  SELECT query_key FROM score_snapshots WHERE installation_id = $1 AND generation = $2 AND query_key <> 'default'
		   ORDER BY created_at DESC LIMIT $3)`, installationID, generation, MaxQuerySnapshots)
	return err
}

func LoadSnapshot(ctx context.Context, q store.DBTX, installationID, generation, userID int64, queryKey string) (json.RawMessage, error) {
	data, _, err := loadSnapshot(ctx, q, installationID, generation, userID, queryKey)
	return data, err
}

// LoadDefaultSnapshot returns data and the publication label from the same authorized row.
func LoadDefaultSnapshot(ctx context.Context, q store.DBTX, installationID, generation, userID int64) (json.RawMessage, bool, error) {
	return loadSnapshot(ctx, q, installationID, generation, userID, "default")
}

func loadSnapshot(ctx context.Context, q store.DBTX, installationID, generation, userID int64, queryKey string) (json.RawMessage, bool, error) {
	var data json.RawMessage
	var provisional bool
	err := q.QueryRow(ctx, `SELECT ss.result, ss.provisional FROM score_snapshots ss
		JOIN user_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = $4
		WHERE ss.installation_id = $1 AND ss.generation = $2 AND ss.query_key = $3`,
		installationID, generation, queryKey, userID).Scan(&data, &provisional)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	return data, provisional, err
}
