package administration

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/ordering"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/audit"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
)

var auditActionPattern = regexp.MustCompile(`^[a-z][a-z_]*(\.[a-z][a-z_]*)+$`)

func (h *Handler) Audit(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	if !validateQuery(w, r, "action", "page", "per_page", "order") {
		return
	}
	query := r.URL.Query()
	action := query.Get("action")
	if query.Has("action") && (len(action) > 100 || !auditActionPattern.MatchString(action)) {
		response.Error(w, r, http.StatusBadRequest, "invalid_action", "invalid audit action")
		return
	}
	page, err := paging.Parse(query)
	if err != nil {
		paging.WriteError(w, r)
		return
	}
	order, ok := ordering.ParseSort(w, r, query, []string{"occurred"}, "occurred", func(string) bool { return false })
	if !ok {
		return
	}
	access := h.readOwner(w, r, u)
	if access == nil {
		return
	}
	var entries []audit.Entry
	var total int64
	err = store.WithInstallationReadOnly(r.Context(), h.Pool, u.Principal(), access.InstallationID, func(tx pgx.Tx) error {
		var err error
		entries, total, err = audit.List(r.Context(), tx, u.UserID, access.InstallationID, action, order.Descending, page.Offset(), page.PerPage)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	if err != nil {
		response.InternalError(h.Log, w, r, errors.New("administration audit history lookup failed"))
		return
	}
	response.JSON(w, http.StatusOK, paging.New(entries, page, total))
}
