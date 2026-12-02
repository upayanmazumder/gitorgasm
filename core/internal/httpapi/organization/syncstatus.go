package organization

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type syncStatusResponse struct {
	tenancy.SyncStatus
	People  people.SyncState    `json:"people"`
	Scoring scores.ScoringState `json:"scoring"`
}

// SyncStatus keeps metadata, directory and contribution/scoring progress distinct.
func (s *Handler) SyncStatus(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	instID, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var out syncStatusResponse
	err := store.WithInstallation(r.Context(), s.Pool, u.UserID, instID, func(tx pgx.Tx) error {
		var err error
		out.SyncStatus, err = tenancy.GetSyncStatus(r.Context(), tx, u.UserID, instID)
		if err != nil {
			return err
		}
		out.People, err = people.State(r.Context(), tx, u.UserID, instID)
		if err != nil {
			return err
		}
		out.Scoring, err = scores.GetScoringState(r.Context(), tx, instID, u.UserID)
		return err
	})
	if err != nil {
		s.syncStatusError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}

func (s *Handler) syncStatusError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "not_found", "organization not found")
		return
	}
	response.InternalError(s.Log, w, r, err)
}
