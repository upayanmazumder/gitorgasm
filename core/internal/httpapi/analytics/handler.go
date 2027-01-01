package analytics

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type Handler struct {
	Pool *pgxpool.Pool
	Log  *slog.Logger
	Now  func() time.Time
}

type State struct {
	scores.ScoringState
	Fresh   bool `json:"fresh"`
	Pending bool `json:"pending"`
}

type OverviewResponse struct {
	State          State      `json:"state"`
	From           *time.Time `json:"from"`
	To             *time.Time `json:"to"`
	LastActivityAt *time.Time `json:"last_activity_at"`
	analyticsstore.Overview
}

type ContributorResponse struct {
	UserID         int64                                  `json:"user_id"`
	UserLogin      string                                 `json:"user_login"`
	From           *time.Time                             `json:"from"`
	To             *time.Time                             `json:"to"`
	LastActivityAt *time.Time                             `json:"last_activity_at"`
	Repositories   paging.Page[analyticsstore.Repository] `json:"repositories"`
	State          State                                  `json:"state"`
	analyticsstore.Totals
}

type HeatmapResponse struct {
	From  *time.Time           `json:"from"`
	To    *time.Time           `json:"to"`
	Days  []analyticsstore.Day `json:"days"`
	State State                `json:"state"`
}

func (s *Handler) state(raw scores.ScoringState) State {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	pending := raw.LastIngestedAt == nil || raw.PendingWork || raw.InputVersion != contributions.InputVersion || raw.Generation != raw.ScoredGeneration
	fresh := !pending && !raw.IngestionFailed && !raw.LastIngestedAt.Before(now.UTC().Add(-24*time.Hour))
	return State{ScoringState: raw, Fresh: fresh, Pending: pending}
}

const analyticsStatementTimeoutMS = "20000"

var (
	errInvalidQuery         = errors.New("invalid analytics query")
	errOrganizationNotFound = errors.New("organization not found")
)

func (s *Handler) readOnly(ctx context.Context, installationID int64, p store.Principal, fn func(pgx.Tx, scores.ScoringState) error) error {
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('statement_timeout', $1, true)", analyticsStatementTimeoutMS); err != nil {
			return err
		}
		if err := store.BindInstallation(ctx, tx, p, installationID); err != nil {
			return err
		}
		raw, err := scores.GetScoringState(ctx, tx, installationID, p.UserID)
		if errors.Is(err, store.ErrNotFound) {
			return errOrganizationNotFound
		}
		if err != nil {
			return err
		}
		return fn(tx, raw)
	})
}

func (s *Handler) readError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errInvalidQuery):
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "query parameters are invalid")
	case errors.Is(err, paging.ErrInvalid):
		paging.WriteError(w, r)
	case errors.Is(err, errOrganizationNotFound):
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
	case errors.Is(err, store.ErrNotFound):
		response.Error(w, r, http.StatusNotFound, "contributor_not_found", "organization or contributor not found")
	default:
		response.InternalError(s.Log, w, r, err)
	}
}
