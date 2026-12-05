package execution

import (
	"context"
	"errors"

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
