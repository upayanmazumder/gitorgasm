package scores

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

const (
	scoreRequestTimeout = 25 * time.Second
	scoreStatementLimit = 20 * time.Second
)

func (s *Handler) Query(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	decoded, ok := readScoreQuery(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), scoreRequestTimeout)
	defer cancel()
	result, err := s.runQuery(ctx, id, u.UserID, decoded)
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, result)
}

// runQuery is shared by JSON queries and exports so neither can score different inputs.
func (s *Handler) runQuery(ctx context.Context, id, userID int64, decoded scoreQuery) (scoreResponse, error) {
	var out scoreResponse
	var generation int64
	var key string
	var input *scorer.Input
	calculated := false
	err := scorer.ReadOnlyUser(ctx, s.Pool, userID, id, scoreStatementLimit, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if state.Generation == 0 || state.ScoredGeneration != state.Generation || state.DataAsOf == nil {
			return errScoresPending
		}
		generation = state.Generation
		effective := decoded
		if _, explicit := decoded["rules"]; !explicit {
			rules, err := scores.ActiveRules(ctx, tx, id, userID)
			if err != nil {
				return err
			}
			if rules != nil {
				effective = make(scoreQuery, len(decoded)+1)
				for k, v := range decoded {
					effective[k] = v
				}
				effective["rules"] = rules
			}
		}
		query := effective.withAsOf(*state.DataAsOf).encode()
		sum := sha256.Sum256(query)
		key = hex.EncodeToString(sum[:])
		out.Data, err = scores.LoadSnapshot(ctx, tx, id, generation, userID, key)
		if err != nil {
			return err
		}
		if out.Data != nil {
			return nil
		}
		login, err := tenancy.InstallationLogin(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		input, err = s.Scorer.PrepareUserInput(ctx, tx, id, userID, login, query)
		return err
	})
	if input != nil {
		defer func() { _ = input.Close() }()
	}
	if err != nil {
		return scoreResponse{}, err
	}
	if input != nil {
		if err := s.Scorer.ValidateInput(ctx, input); err != nil {
			return scoreResponse{}, err
		}
		out.Data, err = s.Scorer.Calculate(ctx, input)
		if err != nil {
			return scoreResponse{}, err
		}
		calculated = true
	}
	// The input transaction must close before publication. CAS rejects any generation
	// that advanced while the subprocess was running, including on cached requests.
	err = store.WithInstallation(ctx, s.Pool, userID, id, func(tx pgx.Tx) error {
		if calculated {
			if err := scores.StoreSnapshot(ctx, tx, id, generation, userID, key, out.Data, false); err != nil {
				return err
			}
		}
		current, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if current.Generation != generation {
			return scores.ErrStaleGeneration
		}
		out.State = current
		out.Fresh = scoreFresh(current, s.Now())
		return nil
	})
	if errors.Is(err, scores.ErrStaleGeneration) {
		if ensureErr := s.ensureCurrent(ctx, id, userID); ensureErr != nil {
			return scoreResponse{}, ensureErr
		}
	}
	return out, err
}

func (s *Handler) ensureCurrent(ctx context.Context, id, userID int64) error {
	return store.WithInstallation(ctx, s.Pool, userID, id, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if state.Generation == 0 || state.ScoredGeneration >= state.Generation {
			return nil
		}
		_, err = s.Jobs.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: state.Generation}, nil)
		return err
	})
}
