package access

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type resolvedKey struct{}

type resolvedOrganization struct {
	login string
	id    int64
}

// WithResolvedOrganization records an organization the session middleware already authorized for this request.
func WithResolvedOrganization(ctx context.Context, login string, id int64) context.Context {
	return context.WithValue(ctx, resolvedKey{}, resolvedOrganization{login: login, id: id})
}

// ResolveOrganization hides unknown and forbidden organizations to prevent tenant enumeration.
// An organization resolved earlier in the same request is reused without another query.
func ResolveOrganization(pool *pgxpool.Pool, log *slog.Logger, w http.ResponseWriter, r *http.Request, u *identity.SessionUser) (int64, bool) {
	if cached, ok := r.Context().Value(resolvedKey{}).(resolvedOrganization); ok && strings.EqualFold(cached.login, r.PathValue("login")) {
		return cached.id, true
	}
	var id int64
	err := store.WithUser(r.Context(), pool, u.Principal(), func(tx pgx.Tx) error {
		var err error
		id, err = tenancy.AccessibleInstallation(r.Context(), tx, u.UserID, r.PathValue("login"))
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return 0, false
	}
	if err != nil {
		response.InternalError(log, w, r, err)
		return 0, false
	}
	return id, true
}
