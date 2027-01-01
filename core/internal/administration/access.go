package administration

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/sync/errgroup"

	"github.com/upayanmazumder/gitorgasm/core/internal/authn"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/permissions"
	"github.com/upayanmazumder/gitorgasm/core/internal/secure"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/identity"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type Actor struct {
	GitHubID int64  `json:"github_id"`
	Login    string `json:"login"`
}

type Access struct {
	Organization   string  `json:"organization"`
	Actor          Actor   `json:"actor"`
	CanManage      bool    `json:"can_manage"`
	Reason         *string `json:"reason"`
	MaxBatchSize   int     `json:"max_batch_size"`
	Token          string  `json:"-"`
	InstallationID int64   `json:"-"`
	AccountID      int64   `json:"-"`
	UserID         int64   `json:"-"`
}

// AccessError contains only fixed product copy, never an upstream error or token.
type AccessError struct {
	Status     int
	Code       string
	Message    string
	RetryAfter time.Duration
}

func (e *AccessError) Error() string { return e.Message }

func accessError(status int, code, message string) error {
	return &AccessError{Status: status, Code: code, Message: message}
}

func organizationNotFound() error {
	return accessError(http.StatusNotFound, "organization_not_found", "Organization not found.")
}

func reauthenticationRequired() error {
	return accessError(http.StatusUnauthorized, "github_reauthentication_required", "Sign in again to reconnect your GitHub account.")
}

func internalAccessError() error {
	return accessError(http.StatusInternalServerError, "internal_error", "Unable to authorize organization administration.")
}

// githubAccessError intentionally discards all raw upstream error text.
func githubAccessError(err error) error {
	var api *github.APIError
	if !errors.As(err, &api) {
		return accessError(http.StatusServiceUnavailable, "github_unavailable", "GitHub is temporarily unavailable. Try again later.")
	}
	switch api.Kind {
	case github.KindUnauthorized:
		return reauthenticationRequired()
	case github.KindRateLimited:
		return &AccessError{
			Status:     http.StatusServiceUnavailable,
			Code:       "github_rate_limited",
			Message:    "GitHub has temporarily limited requests. Try again later.",
			RetryAfter: api.RetryAfter,
		}
	case github.KindForbidden:
		return accessError(http.StatusForbidden, "github_forbidden", "GitHub denied access to organization administration.")
	case github.KindNotFound:
		return organizationNotFound()
	default:
		return accessError(http.StatusServiceUnavailable, "github_unavailable", "GitHub is temporarily unavailable. Try again later.")
	}
}

type Authorizer struct {
	Pool             *pgxpool.Pool
	InstallationID   int64
	GitHub           *github.Client
	Keyring          *secure.Keyring
	TokenRefreshSkew time.Duration
	Now              func() time.Time
}

// Check requires current ownership and the Members write capability for People actions.
func (a *Authorizer) Check(ctx context.Context, userID int64, sessionHash []byte, organization string) (*Access, error) {
	return a.check(ctx, userID, sessionHash, organization, true)
}

// CheckOwner checks the same live actor without requiring unrelated GitHub write permissions.
func (a *Authorizer) CheckOwner(ctx context.Context, userID int64, sessionHash []byte, organization string) (*Access, error) {
	return a.check(ctx, userID, sessionHash, organization, false)
}

func (a *Authorizer) check(ctx context.Context, userID int64, sessionHash []byte, organization string, requireMembersWrite bool) (*Access, error) {
	if a.Pool == nil {
		return nil, internalAccessError()
	}
	var tenant *tenancy.AdministrationInstallation
	var credential *identity.SessionCredential
	principal := store.Principal{UserID: userID, SessionHash: sessionHash}
	withUser := func(fn func(pgx.Tx) error) error {
		if a.InstallationID > 0 {
			return store.WithInstallation(ctx, a.Pool, principal, a.InstallationID, fn)
		}
		return store.WithUser(ctx, a.Pool, principal, fn)
	}
	now := time.Now()
	if a.Now != nil {
		now = a.Now()
	}
	err := withUser(func(tx pgx.Tx) error {
		var err error
		credential, err = identity.LookupSessionCredential(ctx, tx, userID, sessionHash, now)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, accessError(http.StatusUnauthorized, "session_expired", "Your session has expired. Sign in again.")
	}
	if err != nil {
		return nil, internalAccessError()
	}
	// Grants belong to the session, so an ended session is reported before its grants.
	err = withUser(func(tx pgx.Tx) error {
		var err error
		tenant, err = tenancy.AccessibleAdministrationInstallation(ctx, tx, userID, organization)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, organizationNotFound()
	}
	if err != nil {
		return nil, internalAccessError()
	}
	if a.GitHub == nil {
		return nil, accessError(http.StatusServiceUnavailable, "github_not_configured", "The GitHub App is not configured on this deployment.")
	}
	manager := authn.Manager{Pool: a.Pool, GitHub: a.GitHub, Keyring: a.Keyring, Skew: a.TokenRefreshSkew, Now: a.Now}
	token, err := manager.Valid(ctx, userID, sessionHash)
	if err != nil {
		if failure, ok := errors.AsType[*authn.TokenError](err); ok {
			return nil, &AccessError{Status: failure.Status, Code: failure.Code, Message: failure.Message, RetryAfter: failure.RetryAfter}
		}
		return nil, internalAccessError()
	}
	// Both lookups run together; their results are still judged in the order below, so
	// installation_suspended and members_permission_required win over membership outcomes.
	var (
		inst                   *models.Installation
		membership             *models.Membership
		instErr, membershipErr error
		lookups                errgroup.Group
	)
	lookups.Go(func() error {
		inst, instErr = a.GitHub.GetInstallation(ctx, tenant.InstallationID)
		return nil
	})
	lookups.Go(func() error {
		membership, membershipErr = a.GitHub.OrganizationMembership(ctx, token, tenant.Organization)
		return nil
	})
	_ = lookups.Wait()
	if instErr != nil {
		return nil, githubAccessError(instErr)
	}
	if inst.ID != tenant.InstallationID || inst.Account == nil || inst.Account.ID != tenant.AccountID || !strings.EqualFold(inst.Account.Name(), tenant.Organization) {
		return nil, organizationNotFound()
	}
	access := &Access{
		Organization: tenant.Organization, Actor: Actor{GitHubID: credential.GitHubID, Login: credential.Login}, MaxBatchSize: MaxTargets,
		InstallationID: tenant.InstallationID, AccountID: tenant.AccountID, UserID: userID,
	}
	deny := func(reason string) (*Access, error) { access.Reason = &reason; return access, nil }
	if tenant.AccountType != "Organization" || inst.Account.Kind() != "Organization" {
		return deny("unsupported_account")
	}
	if tenant.Suspended || inst.SuspendedAt != nil {
		return deny("installation_suspended")
	}
	if requireMembersWrite && !permissions.Satisfies(inst.Permissions["members"], "write") {
		return deny("members_permission_required")
	}
	if github.IsKind(membershipErr, github.KindNotFound) {
		return deny("not_owner")
	}
	if membershipErr != nil {
		return nil, githubAccessError(membershipErr)
	}
	if membership.Organization == nil || membership.Organization.ID != tenant.AccountID || !strings.EqualFold(membership.Organization.Login, tenant.Organization) {
		return nil, organizationNotFound()
	}
	if membership.User != nil && membership.User.ID != credential.GitHubID {
		return nil, reauthenticationRequired()
	}
	if membership.State != "active" || membership.Role != RoleAdmin {
		return deny("not_owner")
	}
	access.CanManage = true
	access.Token = token
	return access, nil
}
