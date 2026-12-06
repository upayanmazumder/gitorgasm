package scores

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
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

// snapshotRef identifies a stored snapshot that matched the current generation.
type snapshotRef struct {
	Generation int64
	Key        string
	State      scores.ScoringState
	Fresh      bool
	Period     periodBounds
}

func (s *Handler) Query(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	board, ok := readBoardParams(w, r)
	if !ok {
		return
	}
	decoded, ok := readScoreQuery(w, r)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), scoreRequestTimeout)
	defer cancel()
	ref, err := s.ensureSnapshot(ctx, id, u.UserID, decoded)
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	out := scoreResponse{Period: ref.Period, State: ref.State, Fresh: ref.Fresh}
	err = store.WithInstallation(ctx, s.Pool, u.UserID, id, func(tx pgx.Tx) error {
		return out.loadPage(ctx, tx, id, ref.Generation, u.UserID, u.GitHubID, ref.Key, board)
	})
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}

// ensureSnapshot is shared by JSON queries and exports so neither can score different inputs.
// It calculates and stores the snapshot when the current generation has none.
func (s *Handler) ensureSnapshot(ctx context.Context, id, userID int64, decoded scoreQuery) (snapshotRef, error) {
	var ref snapshotRef
	var input *scorer.Input
	// A charge is kept only when a scorer process ran: a failed run still cost the slot.
	var charge *scoreCharge
	var ran bool
	defer func() {
		if charge != nil && !ran {
			s.Runs.refund(charge)
		}
	}()
	err := scorer.ReadOnlyUser(ctx, s.Pool, userID, id, scoreStatementLimit, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if state.InputProvisional || state.Generation == 0 || state.ScoredGeneration != state.Generation || state.DataAsOf == nil {
			return errScoresPending
		}
		ref.Generation = state.Generation
		effective := decoded
		if _, explicit := decoded["rules"]; !explicit {
			rules, err := scores.ActiveRules(ctx, tx, id, userID)
			if err != nil {
				return err
			}
			if rules != nil {
				effective = make(scoreQuery, len(decoded)+1)
				maps.Copy(effective, decoded)
				effective["rules"] = rules
			}
		}
		anchored := effective.withAsOf(*state.DataAsOf)
		query := anchored.encode()
		sum := sha256.Sum256(query)
		ref.Key = hex.EncodeToString(sum[:])
		exists, err := scores.SnapshotExists(ctx, tx, id, ref.Generation, userID, ref.Key)
		if err != nil {
			return err
		}
		if !exists {
			reserved, retry, ok := s.Runs.allow(id, userID)
			if !ok {
				return &rateLimitedError{retry: retry}
			}
			charge = reserved
			login, err := tenancy.InstallationLogin(ctx, tx, id, userID)
			if err != nil {
				return err
			}
			input, err = s.Scorer.PrepareUserInput(ctx, tx, id, userID, login, query)
			if err != nil {
				return err
			}
		}
		ref.Period, err = resolvePeriod(anchored)
		return err
	})
	if input != nil {
		defer func() { _ = input.Close() }()
	}
	if errors.Is(err, errInvalidPeriod) {
		err = scorer.ErrInvalidQuery
	}
	if err != nil {
		return snapshotRef{}, err
	}
	var data []byte
	if input != nil {
		ran = true
		data, err = s.Scorer.Calculate(ctx, input)
		if err != nil {
			return snapshotRef{}, err
		}
	}
	// The input transaction must close before publication. CAS rejects any generation
	// that advanced while the subprocess was running, including on cached requests.
	err = store.WithInstallation(ctx, s.Pool, userID, id, func(tx pgx.Tx) error {
		if data != nil {
			if err := scores.StoreSnapshot(ctx, tx, id, ref.Generation, userID, ref.Key, data, false); err != nil {
				return err
			}
		}
		current, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if current.Generation != ref.Generation {
			return scores.ErrStaleGeneration
		}
		ref.State = current
		ref.Fresh = scoreFresh(current, s.Now())
		return nil
	})
	if errors.Is(err, scores.ErrStaleGeneration) {
		if ensureErr := s.ensureCurrent(ctx, id, userID); ensureErr != nil {
			return snapshotRef{}, ensureErr
		}
	}
	if err != nil {
		return snapshotRef{}, err
	}
	return ref, nil
}

func (s *Handler) ensureCurrent(ctx context.Context, id, userID int64) error {
	return store.WithInstallation(ctx, s.Pool, userID, id, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if state.InputProvisional || state.Generation == 0 || state.ScoredGeneration >= state.Generation {
			return nil
		}
		_, err = s.Jobs.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: state.Generation}, nil)
		return err
	})
}
