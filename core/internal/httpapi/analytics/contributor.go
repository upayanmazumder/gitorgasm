package analytics

import (
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

func (s *Handler) Contributor(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	query, err := queryValues(r, "from", "to", "cursor", "limit")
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
	limit := 50
	if query.Has("limit") {
		limit, err = strconv.Atoi(query.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			s.readError(w, r, errInvalidQuery)
			return
		}
	}
	id, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	out := ContributorResponse{UserID: contributor, Totals: analyticsstore.Totals{Counts: analyticsstore.EmptyCounts()},
		Repositories: RepositoryPage{Data: []analyticsstore.Repository{}}}
	err = pgx.BeginTxFunc(r.Context(), s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := store.BindInstallation(r.Context(), tx, u.UserID, id); err != nil {
			return err
		}
		raw, err := scores.GetScoringState(r.Context(), tx, id, u.UserID)
		if err != nil {
			return err
		}
		out.State = s.state(raw)
		out.UserLogin, err = analyticsstore.ContributorLogin(r.Context(), tx, id, u.UserID, contributor)
		if err != nil {
			return err
		}
		out.From, out.To, err = anchoredBounds(from, to, raw.LastIngestedAt)
		if err != nil {
			return err
		}
		after, err := decodeCursor(query.Get("cursor"), id, contributor, out.From, out.To)
		if err != nil || out.From == nil || out.To == nil {
			return err
		}
		out.Totals, err = analyticsstore.ReadTotals(r.Context(), tx, id, u.UserID, contributor, *out.From, *out.To)
		if err != nil {
			return err
		}
		repositories, err := analyticsstore.ContributorRepositories(r.Context(), tx, id, u.UserID, contributor, *out.From, *out.To, after, limit+1)
		if err != nil {
			return err
		}
		out.Repositories.Data = repositories
		if len(repositories) > limit {
			out.Repositories.Data = repositories[:limit]
			next, err := encodeCursor(id, contributor, *out.From, *out.To, repositories[limit-1])
			if err != nil {
				return err
			}
			out.Repositories.NextCursor = &next
		}
		return nil
	})
	if err != nil {
		s.readError(w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}
