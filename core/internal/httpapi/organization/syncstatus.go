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
	People     people.SyncState        `json:"people"`
	Scoring    scores.ScoringState     `json:"scoring"`
	Processing scores.ProcessingStatus `json:"processing"`
}

// SyncStatus keeps metadata, directory and contribution/scoring progress distinct.
func (s *Handler) SyncStatus(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	instID, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var out syncStatusResponse
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := store.BindInstallation(ctx, tx, u.Principal(), instID); err != nil {
			return err
		}
		var err error
		out.SyncStatus, err = tenancy.GetSyncStatus(ctx, tx, u.UserID, instID)
		if err != nil {
			return err
		}
		out.People, err = people.State(ctx, tx, u.UserID, instID)
		if err != nil {
			return err
		}
		out.Scoring, err = scores.GetScoringState(ctx, tx, instID, u.UserID)
		if err != nil {
			return err
		}
		out.Processing, err = scores.GetProcessingStatus(ctx, tx, instID, u.UserID)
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
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	response.InternalError(s.Log, w, r, err)
}
