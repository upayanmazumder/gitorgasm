package scores

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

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

// WorkerUnpublishedGeneration returns zero if the bound installation has no scores to publish.
func WorkerUnpublishedGeneration(ctx context.Context, q store.DBTX, installationID int64) (int64, error) {
	var generation int64
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT generation FROM scoring_state
		WHERE installation_id = $1 AND generation > scored_generation), 0)`, installationID).Scan(&generation)
	return generation, err
}

const scoringStateSelect = `SELECT COALESCE(state.generation, 0), COALESCE(state.scored_generation, 0),
	state.last_ingested_at, state.last_scored_at, state.last_failed_at IS NOT NULL,
	COALESCE(state.input_version, 0), state.data_as_of,
	EXISTS (SELECT FROM contribution_runs cr WHERE cr.installation_id = i.github_id AND cr.completed_at IS NULL)
	    OR EXISTS (SELECT FROM contribution_dirty_sources ds WHERE ds.installation_id = i.github_id)
	FROM installations i
	LEFT JOIN scoring_state state ON state.installation_id = i.github_id`

func scanScoringState(row pgx.Row) (ScoringState, error) {
	var s ScoringState
	err := row.Scan(&s.Generation, &s.ScoredGeneration, &s.LastIngestedAt, &s.LastScoredAt, &s.IngestionFailed,
		&s.InputVersion, &s.DataAsOf, &s.PendingWork)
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
	if _, err := tx.Exec(ctx, `INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES ($1, $2, $3, $4) ON CONFLICT (installation_id, generation, query_key)
		DO UPDATE SET result = EXCLUDED.result, created_at = now()`, installationID, generation, queryKey, result); err != nil {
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
	_, err = tx.Exec(ctx, `DELETE FROM score_snapshots WHERE installation_id = $1 AND generation = $2
		AND query_key <> 'default' AND query_key NOT IN (
		  SELECT query_key FROM score_snapshots WHERE installation_id = $1 AND generation = $2 AND query_key <> 'default'
		   ORDER BY created_at DESC LIMIT $3)`, installationID, generation, MaxQuerySnapshots)
	return err
}

func LoadSnapshot(ctx context.Context, q store.DBTX, installationID, generation, userID int64, queryKey string) (json.RawMessage, error) {
	var data json.RawMessage
	err := q.QueryRow(ctx, `SELECT ss.result FROM score_snapshots ss
		JOIN user_installations ui ON ui.installation_id = ss.installation_id AND ui.user_id = $4
		WHERE ss.installation_id = $1 AND ss.generation = $2 AND ss.query_key = $3`,
		installationID, generation, queryKey, userID).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return data, err
}
