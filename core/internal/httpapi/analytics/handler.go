package analytics

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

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

var errInvalidQuery = errors.New("invalid analytics query")

func (s *Handler) readError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errInvalidQuery):
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "query parameters are invalid")
	case errors.Is(err, paging.ErrInvalid):
		paging.WriteError(w, r)
	case errors.Is(err, store.ErrNotFound):
		response.Error(w, r, http.StatusNotFound, "contributor_not_found", "organization or contributor not found")
	default:
		response.InternalError(s.Log, w, r, err)
	}
}
