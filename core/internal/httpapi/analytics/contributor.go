package analytics

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

func (s *Handler) Contributor(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	query, err := queryValues(r, "from", "to", "page", "per_page")
	if err != nil {
		s.readError(w, r, err)
		return
	}
	contributor, err := contributorID(r)
	if err != nil {
		s.readError(w, r, err)
		return
	}
	from, to, err := requestedBounds(query)
	if err != nil {
		s.readError(w, r, err)
		return
	}
	page, err := paging.Parse(query)
	if err != nil {
		s.readError(w, r, err)
		return
	}
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	out := ContributorResponse{UserID: contributor, Counts: analyticsstore.EmptyCounts(),
		Repositories: paging.New([]analyticsstore.Repository{}, page, 0)}
	err = s.readOnly(r.Context(), id, u.Principal(), func(tx pgx.Tx, raw scores.ScoringState) error {
		out.State = s.state(raw)
		var err error
		out.UserLogin, err = analyticsstore.ContributorLogin(r.Context(), tx, id, u.UserID, contributor)
		if err != nil {
			return err
		}
		out.LastActivityAt, err = analyticsstore.LastActivity(r.Context(), tx, id, u.UserID, contributor)
		if err != nil {
			return err
		}
		out.From, out.To, err = anchoredBounds(from, to, raw.LastIngestedAt)
		if err != nil || out.From == nil || out.To == nil {
			return err
		}
		out.Totals, err = analyticsstore.ReadTotals(r.Context(), tx, id, u.UserID, contributor, *out.From, *out.To)
		if err != nil {
			return err
		}
		repositories, total, err := analyticsstore.ContributorRepositories(r.Context(), tx, id, u.UserID, contributor, *out.From, *out.To, page.Offset(), page.PerPage)
		if err != nil {
			return err
		}
		out.Repositories = paging.New(repositories, page, total)
		return nil
	})
	if err != nil {
		s.readError(w, r, err)
		return
	}
	if err := response.CachedJSON(w, r, out); err != nil {
		response.InternalError(s.Log, w, r, err)
	}
}
