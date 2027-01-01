package organization

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type organizationList struct {
	Data []tenancy.Organization `json:"data"`
}

func (s *Handler) List(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	var orgs []tenancy.Organization
	err := store.WithUser(r.Context(), s.Pool, u.Principal(), func(tx pgx.Tx) error {
		var err error
		orgs, err = tenancy.ListOrganizations(r.Context(), tx, u.Principal())
		return err
	})
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	if orgs == nil {
		orgs = []tenancy.Organization{}
	}
	response.JSON(w, http.StatusOK, organizationList{Data: orgs})
}
