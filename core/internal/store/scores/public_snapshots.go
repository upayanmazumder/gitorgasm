package scores

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores/scoresdb"
)

// PublicScoringState is what anonymous readers may see of an installation's scoring progress.
type PublicScoringState struct {
	ScoredGeneration int64
	DataAsOf         *time.Time
}

// GetPublicScoringState reads one installation inside a public-bound transaction.
func GetPublicScoringState(ctx context.Context, q store.DBTX, installationID int64) (PublicScoringState, error) {
	row, err := queries.GetPublicScoringState(ctx, q, installationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicScoringState{}, store.ErrNotFound
	}
	if err != nil {
		return PublicScoringState{}, err
	}
	if row.ScoredGeneration == 0 {
		return PublicScoringState{}, nil
	}
	asOf := row.PublicDataAsOf
	if asOf == nil && !row.InputProvisional && row.StateScored {
		asOf = row.StateDataAsOf
	}
	return PublicScoringState{ScoredGeneration: row.ScoredGeneration, DataAsOf: asOf}, nil
}

// PublicBoardCounts holds the row count of each public board; there is no team board.
type PublicBoardCounts struct {
	Contributors int64 `json:"contributors"`
	Repositories int64 `json:"repositories"`
}

// LoadPublicSnapshotPage is LoadSnapshotPage over the generation's 'public' snapshot, which
// was scored from public repositories only. found is false when that snapshot does not exist.
func LoadPublicSnapshotPage(ctx context.Context, q store.DBTX, installationID, generation int64, view, search, sort string,
	descending bool, offset, limit int,
) (rows json.RawMessage, total int64, counts PublicBoardCounts, found bool, err error) {
	if view != ViewContributors && view != ViewRepositories {
		return nil, 0, PublicBoardCounts{}, false, errors.New("invalid public score board view")
	}
	if offset < 0 || limit < 1 || limit > store.MaxPageLimit {
		return nil, 0, PublicBoardCounts{}, false, store.ErrInvalidPage
	}
	row, err := queries.LoadPublicSnapshotPage(ctx, q, scoresdb.LoadPublicSnapshotPageParams{
		InstallationID: installationID, Generation: generation, View: view, Search: store.LikePattern(search),
		Sort: sort, Descending: descending, PageOffset: int64(offset), PageLimit: int64(limit)})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, PublicBoardCounts{}, false, nil
	}
	if err != nil {
		return nil, 0, PublicBoardCounts{}, false, err
	}
	return row.BoardRows, row.Total, PublicBoardCounts{Contributors: row.Contributors, Repositories: row.Repositories}, true, nil
}

// WithPublicActivity adds the overview's activity to a public board scored from the same input.
func WithPublicActivity(result json.RawMessage, activity any) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(result, &fields); err != nil {
		return nil, err
	}
	summary, err := json.Marshal(activity)
	if err != nil {
		return nil, err
	}
	fields["activity"] = summary
	return json.Marshal(fields)
}

// PublicActivity returns the activity stored with the generation's public board. found is false
// when that board does not exist or was stored without it.
func PublicActivity(ctx context.Context, q store.DBTX, installationID, generation int64) (activity json.RawMessage, found bool, err error) {
	activity, err = queries.PublicSnapshotActivity(ctx, q, scoresdb.PublicSnapshotActivityParams{InstallationID: installationID, Generation: generation})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return activity, len(activity) > 0 && string(activity) != "null", nil
}
