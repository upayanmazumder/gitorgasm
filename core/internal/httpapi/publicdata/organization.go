package publicdata

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

// reportStatus is the progress of a public report.
type reportStatus struct {
	Status      string     `json:"status"`
	ErrorCode   *string    `json:"error_code"`
	RequestedAt time.Time  `json:"requested_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	DataAsOf    *time.Time `json:"data_as_of"`
}

func statusOf(r publicreports.Report) *reportStatus {
	return &reportStatus{Status: r.Status, ErrorCode: r.ErrorCode, RequestedAt: r.RequestedAt, FinishedAt: r.FinishedAt, DataAsOf: r.DataAsOf}
}

type organizationResponse struct {
	Login          string        `json:"login"`
	Source         string        `json:"source"`
	ReportsEnabled bool          `json:"reports_enabled"`
	DataAsOf       *time.Time    `json:"data_as_of"`
	Report         *reportStatus `json:"report"`
}

// Organization reports where the public data of a login comes from and how current it is.
func (h *Handler) Organization(w http.ResponseWriter, r *http.Request) {
	sub, ok := h.resolve(w, r)
	if !ok {
		return
	}
	out := organizationResponse{Login: sub.Login, Source: sub.Source, ReportsEnabled: h.ReportsEnabled}
	switch sub.Source {
	case sourceInstallation:
		asOf, err := h.installedDataAsOf(r, sub.InstallationID)
		if err != nil {
			response.InternalError(h.Log, w, r, err)
			return
		}
		out.DataAsOf = asOf
	case sourceReport:
		out.DataAsOf, out.Report = sub.Report.DataAsOf, statusOf(*sub.Report)
	}
	h.writeJSON(w, r, out)
}

// installedDataAsOf is the end of the scored window, or nil until a generation is scored.
func (h *Handler) installedDataAsOf(r *http.Request, installationID int64) (*time.Time, error) {
	var asOf *time.Time
	err := store.WithPublic(r.Context(), h.Pool, installationID, statementTimeout, func(tx pgx.Tx) error {
		state, err := scores.GetPublicScoringState(r.Context(), tx, installationID)
		if err != nil {
			return err
		}
		if state.ScoredGeneration > 0 {
			asOf = state.DataAsOf
		}
		return nil
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	return asOf, err
}
