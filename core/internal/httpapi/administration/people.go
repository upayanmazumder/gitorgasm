package administration

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/ordering"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

type memberPage struct {
	paging.Page[people.Member]
	State people.SyncState `json:"state"`
}

type invitationPage struct {
	paging.Page[people.Invitation]
	State people.SyncState `json:"state"`
}

func (h *Handler) Members(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r, "role", "q", "page", "per_page", "sort", "order") {
		return
	}
	query := r.URL.Query()
	role := "all"
	if query.Has("role") {
		role = query.Get("role")
	}
	if role != "all" && role != "member" && role != "admin" {
		response.Error(w, r, http.StatusBadRequest, "invalid_role", "role must be all, member or admin")
		return
	}
	rawSearch := query.Get("q")
	if !utf8.ValidString(rawSearch) || strings.ContainsFunc(rawSearch, unicode.IsControl) || utf8.RuneCountInString(rawSearch) > 100 {
		response.Error(w, r, http.StatusBadRequest, "invalid_query", "q must be at most 100 characters without control characters")
		return
	}
	search := strings.TrimSpace(rawSearch)
	page, err := paging.Parse(query)
	if err != nil {
		paging.WriteError(w, r)
		return
	}
	sort, ok := ordering.ParseSort(w, r, query, []string{"login", "role"}, "login", func(string) bool { return true })
	if !ok {
		return
	}
	access := h.readOwner(w, r, u)
	if access == nil {
		return
	}
	var out memberPage
	err = store.WithInstallationReadOnly(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		data, total, err := people.ListMembers(r.Context(), tx, u.UserID, access.InstallationID, role, search,
			sort.Key, sort.Descending, page.Offset(), page.PerPage)
		if err != nil {
			return err
		}
		out.Page = paging.New(data, page, total)
		out.State, err = people.State(r.Context(), tx, u.UserID, access.InstallationID)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}

func (h *Handler) Invitations(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r, "page", "per_page") {
		return
	}
	page, err := paging.Parse(r.URL.Query())
	if err != nil {
		paging.WriteError(w, r)
		return
	}
	access := h.readOwner(w, r, u)
	if access == nil {
		return
	}
	var out invitationPage
	err = store.WithInstallationReadOnly(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		data, total, err := people.ListInvitations(r.Context(), tx, u.UserID, access.InstallationID, page.Offset(), page.PerPage)
		if err != nil {
			return err
		}
		out.Page = paging.New(data, page, total)
		out.State, err = people.State(r.Context(), tx, u.UserID, access.InstallationID)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, out)
}
