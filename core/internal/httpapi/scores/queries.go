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
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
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
	// RequestKey identifies the query without its as_of anchor; empty for the default board.
	RequestKey string
	DataAsOf   time.Time
	// Stale marks the last stored result of the query, shown while new scores are prepared.
	Stale bool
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
	var out scoreResponse
	ctx, cancel := context.WithTimeout(r.Context(), scoreRequestTimeout)
	defer cancel()
	load := func(tx pgx.Tx, ref snapshotRef) error {
		out = scoreResponse{Period: ref.Period, State: ref.State, Fresh: ref.Fresh, Stale: ref.Stale}
		_, err := out.loadPage(ctx, tx, id, ref.Generation, u.UserID, u.GitHubID, ref.Key, board)
		return err
	}
	err := s.ensureSnapshot(ctx, id, u.Principal(), decoded, load)
	if errors.Is(err, errScoresPending) || errors.Is(err, scores.ErrStaleGeneration) {
		err = s.lastResult(ctx, id, u.Principal(), decoded, err, load)
	}
	if err != nil {
		s.scoreError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}

// ensureSnapshot is shared by JSON queries and exports so neither can score different inputs.
// It calculates and stores the snapshot when the current generation has none, then invokes load
// inside the same verification transaction before any concurrent trim can evict it.
func (s *Handler) ensureSnapshot(ctx context.Context, id int64, p store.Principal, decoded scoreQuery, load func(pgx.Tx, snapshotRef) error) error {
	userID := p.UserID
	run := &snapshotRun{}
	defer run.close(s.Runs)
	// Slots come before the snapshot transaction: waiting for one inside it would hold a pooled
	// connection for the whole scorer wait. A busy runner ends the first attempt, the wait happens
	// outside any transaction, and the second attempt uses the reservation.
	err := s.snapshotAttempt(ctx, id, p, decoded, run)
	if errors.Is(err, errScorerSlotNeeded) {
		run.reserved, err = s.Scorer.Reserve(ctx, id, userID)
		if err == nil {
			err = s.snapshotAttempt(ctx, id, p, decoded, run)
		}
	}
	return s.finishSnapshot(ctx, id, p, err, run, load)
}

// errScorerSlotNeeded ends a snapshot attempt that must score but found every slot taken.
var errScorerSlotNeeded = errors.New("scorer slot needed")

// snapshotRun carries one request's state across its snapshot attempts.
type snapshotRun struct {
	ref      snapshotRef
	input    *scorer.Input
	reserved *scorer.Reservation
	// A charge is kept only when a scorer process ran: a failed run still cost the slot.
	charge *scoreCharge
	ran    bool
}

func (run *snapshotRun) close(runs *ScoreGuard) {
	if run.input != nil {
		_ = run.input.Close()
	}
	run.reserved.Release()
	if run.charge != nil && !run.ran {
		runs.refund(run.charge)
	}
}

func (s *Handler) snapshotAttempt(ctx context.Context, id int64, p store.Principal, decoded scoreQuery, run *snapshotRun) error {
	userID := p.UserID
	return scorer.ReadOnlyUser(ctx, s.Pool, p, id, scoreStatementLimit, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		if state.InputProvisional || state.Generation == 0 || state.ScoredGeneration != state.Generation || state.DataAsOf == nil {
			return errScoresPending
		}
		run.ref.Generation, run.ref.DataAsOf = state.Generation, *state.DataAsOf
		effective, err := effectiveQuery(ctx, tx, id, userID, decoded)
		if err != nil {
			return err
		}
		anchored := effective.withAsOf(*state.DataAsOf)
		run.ref.Period, err = resolvePeriod(anchored)
		if err != nil {
			return err
		}
		query := anchored.encode()
		if isDefaultPresetQuery(decoded) {
			run.ref.Key = "default"
		} else {
			run.ref.Key = snapshotKey(effective, query)
			run.ref.RequestKey = requestKey(effective)
		}
		exists, err := scores.SnapshotExists(ctx, tx, id, run.ref.Generation, userID, run.ref.Key)
		if err != nil {
			return err
		}
		if !exists {
			if run.charge == nil {
				reservedCharge, retry, ok := s.Runs.allow(id, userID)
				if !ok {
					return &rateLimitedError{retry: retry}
				}
				run.charge = reservedCharge
			}
			if run.reserved == nil {
				if run.reserved = s.Scorer.TryReserve(id, userID); run.reserved == nil {
					return errScorerSlotNeeded
				}
			}
			login, err := tenancy.InstallationLogin(ctx, tx, id, userID)
			if err != nil {
				return err
			}
			// The scorer selects the period's events; the padded window only skips the rest of the history.
			window := contributions.NewScoreInputWindow(run.ref.Period.Start, run.ref.Period.End)
			run.input, err = s.Scorer.PrepareUserInput(ctx, tx, run.reserved, id, userID, login, query, window)
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Handler) finishSnapshot(ctx context.Context, id int64, p store.Principal, err error, run *snapshotRun,
	load func(pgx.Tx, snapshotRef) error,
) error {
	userID := p.UserID
	ref, input := run.ref, run.input
	if errors.Is(err, errInvalidPeriod) {
		err = scorer.ErrInvalidQuery
	}
	if err != nil {
		return err
	}
	var data []byte
	if input != nil {
		run.ran = true
		data, err = s.Scorer.Calculate(ctx, input)
		if err != nil {
			return err
		}
	}
	// The input transaction must close before publication. CAS rejects any generation
	// that advanced while the subprocess was running, including on cached requests.
	err = store.WithInstallation(ctx, s.Pool, p, id, func(tx pgx.Tx) error {
		if data != nil {
			snap := scores.QuerySnapshot{Key: ref.Key, RequestKey: ref.RequestKey, DataAsOf: ref.DataAsOf}
			if err := scores.StoreSnapshot(ctx, tx, id, ref.Generation, userID, snap, data); err != nil {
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
		return load(tx, ref)
	})
	if errors.Is(err, scores.ErrStaleGeneration) {
		if ensureErr := s.ensureCurrent(ctx, id, p); ensureErr != nil {
			return ensureErr
		}
	}
	return err
}

// effectiveQuery adds the organization's active rules when the query names none.
func effectiveQuery(ctx context.Context, tx pgx.Tx, id, userID int64, decoded scoreQuery) (scoreQuery, error) {
	if _, explicit := decoded["rules"]; explicit {
		return decoded, nil
	}
	rules, err := scores.ActiveRules(ctx, tx, id, userID)
	if err != nil || rules == nil {
		return decoded, err
	}
	effective := make(scoreQuery, len(decoded)+1)
	maps.Copy(effective, decoded)
	effective["rules"] = rules
	return effective, nil
}

// snapshotKey keeps a request-anchored preset apart from the same preset anchored at the watermark.
func snapshotKey(effective scoreQuery, anchored []byte) string {
	sum := sha256.Sum256(anchored)
	if period, ok := effective["period"].(map[string]any); ok && period["kind"] == "preset" && period["as_of"] != nil {
		sum = sha256.Sum256(append([]byte("fixed:"), anchored...))
	}
	return hex.EncodeToString(sum[:])
}

// requestKey identifies an effective query across generations: the same request asked again
// after a sync, before the server anchors its period.
func requestKey(effective scoreQuery) string {
	sum := sha256.Sum256(effective.encode())
	return hex.EncodeToString(sum[:])
}

// lastResult answers a request that cannot be scored yet with the last stored result of the same
// query, marked stale. Without one it returns cause.
func (s *Handler) lastResult(ctx context.Context, id int64, p store.Principal, decoded scoreQuery, cause error, load func(pgx.Tx, snapshotRef) error) error {
	userID := p.UserID
	return scorer.ReadOnlyUser(ctx, s.Pool, p, id, scoreStatementLimit, func(tx pgx.Tx) error {
		state, err := scores.GetScoringState(ctx, tx, id, userID)
		if err != nil {
			return err
		}
		effective, err := effectiveQuery(ctx, tx, id, userID, decoded)
		if err != nil {
			return err
		}
		key := ""
		if !isDefaultPresetQuery(decoded) {
			key = requestKey(effective)
		}
		last, found, err := scores.LastFinalSnapshot(ctx, tx, id, userID, key)
		if err != nil {
			return err
		}
		if !found || last.DataAsOf.IsZero() {
			return cause
		}
		period, err := resolvePeriod(effective.withAsOf(last.DataAsOf))
		if err != nil {
			return cause
		}
		return load(tx, snapshotRef{Generation: last.Generation, Key: last.Key, State: state, Period: period, Stale: true})
	})
}

func isDefaultPresetQuery(decoded scoreQuery) bool {
	if _, hasRules := decoded["rules"]; hasRules {
		return false
	}
	if rawFilter, hasFilter := decoded["filter"]; hasFilter {
		f, ok := rawFilter.(map[string]any)
		if !ok || len(f) > 0 {
			return false
		}
	}
	period, ok := decoded["period"].(map[string]any)
	return ok && len(period) == 2 && period["kind"] == "preset" && period["preset"] == "last30_days"
}

func (s *Handler) ensureCurrent(ctx context.Context, id int64, p store.Principal) error {
	userID := p.UserID
	return store.WithInstallation(ctx, s.Pool, p, id, func(tx pgx.Tx) error {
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
