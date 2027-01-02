package execution

import (
	"context"
	"errors"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
)

// GitHubFailureCode classifies an error into the stored ingestion failure vocabulary.
// GitHub API failures win over cancellation so a wrapped classified error keeps its cause.
func GitHubFailureCode(err error) string {
	if err == nil {
		return ""
	}
	if api, ok := errors.AsType[*github.APIError](err); ok {
		switch api.Kind {
		case github.KindRateLimited:
			return "github_rate_limited"
		case github.KindTransient:
			return "github_unavailable"
		case github.KindUnauthorized, github.KindForbidden:
			return "github_forbidden"
		case github.KindNotFound:
			return "installation_not_found"
		default:
			return "github_invalid"
		}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "interrupted"
	}
	return "internal_error"
}

// InfrastructureError reports a database or network failure rather than a property of the object being read.
func InfrastructureError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		// Data and constraint errors come from one object's rows and repeat on every attempt.
		return !strings.HasPrefix(pgErr.Code, "22") && !strings.HasPrefix(pgErr.Code, "23")
	}
	_, ok := errors.AsType[net.Error](err)
	return ok || pgconn.Timeout(err)
}

// InstallationFailure reports a failure of the installation's credential or of the request budget's storage:
// no request for the object was answered, so nothing about the object may be concluded from it.
func InstallationFailure(err error) bool {
	if _, ok := errors.AsType[*github.CredentialError](err); ok {
		return true
	}
	_, ok := errors.AsType[*github.BudgetError](err)
	return ok
}
