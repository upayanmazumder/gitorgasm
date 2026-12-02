package organization

import (
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type listResponse[T any] struct {
	Data       []T     `json:"data"`
	NextCursor *string `json:"next_cursor"`
}

func (s *Handler) List(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	var orgs []tenancy.Organization
	err := store.WithUser(r.Context(), s.Pool, u.UserID, func(tx pgx.Tx) error {
		var err error
		orgs, err = tenancy.ListOrganizations(r.Context(), tx, u.UserID)
		return err
	})
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	response.JSON(w, http.StatusOK, listResponse[tenancy.Organization]{Data: orgs})
}
