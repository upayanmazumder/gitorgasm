package organization

import (
	"net/http"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/access"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/ordering"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

var repositorySorts = []string{"name", "pushed", "stars"}

func (s *Handler) Repositories(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "query parameters are malformed")
		return
	}
	for key, values := range q {
		if (key != "q" && key != "page" && key != "per_page" && key != "sort" && key != "order" && key != "visibility" && key != "kind") || len(values) != 1 {
			response.Error(w, r, http.StatusBadRequest, "invalid_query", "query parameters are unknown or repeated")
			return
		}
	}
	search := q.Get("q")
	if !utf8.ValidString(search) || strings.ContainsFunc(search, unicode.IsControl) {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "q must be valid UTF-8 without control characters")
		return
	}
	search = strings.ToLower(strings.TrimSpace(search))
	if utf8.RuneCountInString(search) > 100 {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "q must contain at most 100 characters")
		return
	}
	page, err := paging.Parse(q)
	if err != nil {
		paging.WriteError(w, r)
		return
	}
	sort, ok := ordering.ParseSort(w, r, q, repositorySorts, "name", func(key string) bool { return key == "name" })
	if !ok {
		return
	}
	visibility, ok := ordering.Choice(w, r, q, "visibility", []string{"all", "public", "private"}, "all")
	if !ok {
		return
	}
	kind, ok := ordering.Choice(w, r, q, "kind", []string{"all", "source", "fork", "archived"}, "all")
	if !ok {
		return
	}
	instID, ok := access.ResolveOrganization(s.Pool, s.Log, w, r, u)
	if !ok {
		return
	}
	var repos []tenancy.Repository
	var total int64
	err = store.WithInstallation(r.Context(), s.Pool, u.UserID, instID, func(tx pgx.Tx) error {
		var err error
		repos, total, err = tenancy.UserListRepositories(r.Context(), tx, u.UserID, instID, search, sort.Key, sort.Descending,
			visibility, kind, page.Offset(), page.PerPage)
		return err
	})
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, paging.New(repos, page, total))
}
