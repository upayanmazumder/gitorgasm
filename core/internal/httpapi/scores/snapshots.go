package scores

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type scoreResponse struct {
	Data        json.RawMessage     `json:"data"`
	State       scores.ScoringState `json:"state"`
	Fresh       bool                `json:"fresh"`
	Provisional bool                `json:"provisional,omitempty"`
}

func (s *Handler) Get(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var state scores.ScoringState
	var result json.RawMessage
	var provisional bool
	err := scorer.ReadOnlyUser(r.Context(), s.Pool, u.UserID, id, scoreStatementLimit, func(tx pgx.Tx) error {
		var err error
		state, err = scores.GetScoringState(r.Context(), tx, id, u.UserID)
		if err != nil {
			return err
		}
		if state.ScoredGeneration == 0 {
			return errScoresPending
		}
		result, provisional, err = scores.LoadDefaultSnapshot(r.Context(), tx, id, state.ScoredGeneration, u.UserID)
		if err != nil {
			return err
		}
		if result == nil {
			return errors.New("default score snapshot missing")
		}
		return nil
	})
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, scoreResponse{Data: result, State: state, Fresh: !provisional && scoreFresh(state, s.Now()), Provisional: provisional})
}

func scoreFresh(state scores.ScoringState, now time.Time) bool {
	return !state.InputProvisional && !state.IngestionFailed && !state.PendingWork && state.InputVersion == contributions.InputVersion &&
		state.Generation == state.ScoredGeneration && state.LastIngestedAt != nil &&
		!state.LastIngestedAt.Before(now.UTC().Add(-24*time.Hour))
}
