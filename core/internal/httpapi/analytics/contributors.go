package analytics

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	urlquery "github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/query"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

// ContributorsResponse lists contributors for pickers such as the scores filter.
type ContributorsResponse struct {
	Data []analyticsstore.TopContributor `json:"data"`
}

// Contributors returns all-time contributors whose login contains q, busiest first.
func (s *Handler) Contributors(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	query, err := queryValues(r, "q")
	if err != nil {
		s.readError(w, r, err)
		return
	}
	search, err := urlquery.Search(query.Get("q"))
	if err != nil {
		s.readError(w, r, errInvalidQuery)
		return
	}
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var out ContributorsResponse
	err = s.readOnly(r.Context(), id, u.Principal(), func(tx pgx.Tx, _ scores.ScoringState) error {
		var err error
		out.Data, err = analyticsstore.SearchContributors(r.Context(), tx, id, u.UserID, search)
		return err
	})
	if err != nil {
		s.readError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}
