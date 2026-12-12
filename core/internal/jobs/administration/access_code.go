package administration

import (
	"context"
	"errors"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
)

func wait(ctx context.Context, interval time.Duration) error {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func accessFailureCode(err error) string {
	if accessErr, ok := errors.AsType[*administration.AccessError](err); ok {
		return allowedAccessCode(accessErr.Code)
	}
	return "github_unavailable"
}

func allowedAccessCode(code string) string {
	switch code {
	case "session_expired", "organization_not_found", "github_reauthentication_required", "not_owner",
		"members_permission_required", "unsupported_account", "installation_suspended", "github_rate_limited", "github_unavailable", "github_forbidden":
		return code
	default:
		return "github_unavailable"
	}
}
