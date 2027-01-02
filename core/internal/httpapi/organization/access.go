package organization

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/permissions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type accessResponse struct {
	InstallationID      int64                     `json:"installation_id"`
	RepositorySelection string                    `json:"repository_selection"`
	Suspended           bool                      `json:"suspended"`
	Permissions         map[string]string         `json:"permissions"`
	Events              []string                  `json:"events"`
	Requirements        []permissions.Requirement `json:"requirements"`
	Capabilities        permissions.Capabilities  `json:"capabilities"`
	CheckedAt           time.Time                 `json:"checked_at"`
}

// Access reports a live installation check, never a cached success during an outage.
func (s *Handler) Access(w http.ResponseWriter, r *http.Request, u *identity.SessionUser) {
	var stored *tenancy.AdministrationInstallation
	err := store.WithUser(r.Context(), s.Pool, u.Principal(), func(tx pgx.Tx) error {
		var err error
		stored, err = tenancy.AccessibleAdministrationInstallation(r.Context(), tx, u.UserID, r.PathValue("login"))
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	if s.GitHub == nil {
		response.Error(w, r, http.StatusServiceUnavailable, "github_not_configured", "GitHub App is not configured")
		return
	}
	inst, err := s.GitHub.GetInstallation(r.Context(), stored.InstallationID)
	if err != nil {
		accessUpstreamError(w, r, err)
		return
	}
	if inst == nil || inst.Account == nil || inst.ID != stored.InstallationID || inst.Account.ID != stored.AccountID ||
		inst.Account.Kind() != stored.AccountType || !strings.EqualFold(inst.Account.Name(), stored.Organization) ||
		(inst.RepositorySelection != "all" && inst.RepositorySelection != "selected") {
		response.Error(w, r, http.StatusBadGateway, "github_invalid", "GitHub returned an inconsistent installation identity")
		return
	}
	var live tenancy.LiveAccess
	err = store.WithInstallation(r.Context(), s.Pool, u.Principal(), stored.InstallationID, func(tx pgx.Tx) error {
		var err error
		live, err = tenancy.StoreLiveAccess(r.Context(), tx, u.UserID, inst, stored.SuspendedAt)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		response.Error(w, r, http.StatusNotFound, "organization_not_found", "organization not found")
		return
	}
	if err != nil {
		response.InternalError(s.Log, w, r, err)
		return
	}
	if inst.Permissions == nil {
		inst.Permissions = map[string]string{}
	}
	if inst.Events == nil {
		inst.Events = []string{}
	}
	// The stored suspension counts, since one recorded during the GitHub request is kept.
	suspended := live.SuspendedAt != nil
	report := permissions.Evaluate(inst.Permissions, inst.Events, suspended)
	response.JSON(w, http.StatusOK, accessResponse{InstallationID: inst.ID, RepositorySelection: inst.RepositorySelection,
		Suspended: suspended, Permissions: inst.Permissions, Events: inst.Events,
		Requirements: report.Requirements, Capabilities: report.Capabilities, CheckedAt: live.CheckedAt})
}

func accessUpstreamError(w http.ResponseWriter, r *http.Request, err error) {
	var api *github.APIError
	if errors.As(err, &api) && api.Kind == github.KindRateLimited {
		seconds := max(1, int((api.RetryAfter+time.Second-1)/time.Second))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		response.Error(w, r, http.StatusServiceUnavailable, "github_rate_limited", "GitHub rate limit reached; retry later")
		return
	}
	response.Error(w, r, http.StatusBadGateway, "github_unavailable", "GitHub could not confirm installation access; retry later")
}
