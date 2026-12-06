package analytics

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

func (s *Handler) Overview(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	query, err := queryValues(r, "from", "to")
	if err != nil {
		s.readError(w, r, err)
		return
	}
	from, to, err := requestedBounds(query)
	if err != nil {
		s.readError(w, r, err)
		return
	}
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var out OverviewResponse
	err = pgx.BeginTxFunc(r.Context(), s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := store.BindInstallation(r.Context(), tx, u.UserID, id); err != nil {
			return err
		}
		raw, err := scores.GetScoringState(r.Context(), tx, id, u.UserID)
		if err != nil {
			return err
		}
		out.State = s.state(raw)
		out.LastActivityAt, err = analyticsstore.LastActivity(r.Context(), tx, id, u.UserID, 0)
		if err != nil {
			return err
		}
		out.From, out.To, err = anchoredBounds(from, to, raw.LastIngestedAt)
		if err != nil {
			return err
		}
		out.Overview, err = analyticsstore.ReadOverview(r.Context(), tx, id, u.UserID, u.GitHubID, out.From, out.To)
		return err
	})
	if err != nil {
		s.readError(w, r, err)
		return
	}
	if err := response.CachedJSON(w, r, out); err != nil {
		response.InternalError(s.Log, w, r, err)
	}
}
