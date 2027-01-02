package administration

import (
	"context"
	"errors"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func terminal(status, code string) targetOutcome { return targetOutcome{status: status, code: code} }

func validTeam(team *models.TeamResource) bool { return team != nil && team.ID > 0 && team.Slug != "" }
func unavailable() targetOutcome               { return targetOutcome{code: "github_unavailable", stop: true} }

func unknown() targetOutcome {
	return targetOutcome{status: "unknown", code: "outcome_unknown", remainingCode: "github_unavailable", stop: true}
}

func precheckFailure(err error, missingCode string) targetOutcome {
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) {
		return unavailable()
	}
	switch apiErr.Kind {
	case github.KindNotFound:
		return terminal("failed", missingCode)
	case github.KindUnauthorized:
		return targetOutcome{code: "github_reauthentication_required", stop: true}
	case github.KindForbidden:
		return targetOutcome{code: "github_forbidden", stop: true}
	case github.KindRateLimited:
		return targetOutcome{code: "github_rate_limited", stop: true}
	case github.KindInvalid:
		if apiErr.Status == 422 {
			return terminal("failed", "github_invalid")
		}
	default: // Transient failures are unavailable.
	}
	return unavailable()
}

// notFoundCode names the resource a write changes, because a 404 says only that it is gone or hidden.
func notFoundCode(kind string) string {
	switch kind {
	case administration.KindTeamUpdate, administration.KindTeamDelete:
		return "team_not_found"
	case administration.KindInvitationCancellation:
		return "invitation_absent"
	case administration.KindTeamCreate:
		return "organization_not_found"
	case administration.KindTeamMembership, administration.KindTeamMemberRemoval:
		// A team membership path holds both the team and the user, and GitHub does not say which one it could not find.
		return "team_or_user_not_found"
	default:
		return "user_not_found"
	}
}

func writeFailure(ctx context.Context, kind string, err error) targetOutcome {
	remainingCode := "github_unavailable"
	if ctx.Err() != nil {
		remainingCode = "interrupted"
	}
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind == github.KindTransient || (apiErr.Status >= 200 && apiErr.Status < 300) {
		return targetOutcome{status: "unknown", code: "outcome_unknown", remainingCode: remainingCode, stop: true}
	}
	switch apiErr.Kind {
	case github.KindUnauthorized:
		return targetOutcome{status: "failed", code: "github_reauthentication_required", stop: true}
	case github.KindForbidden:
		return targetOutcome{status: "failed", code: "github_forbidden", stop: true}
	case github.KindRateLimited:
		return targetOutcome{status: "failed", code: "github_rate_limited", stop: true}
	case github.KindNotFound:
		return terminal("failed", notFoundCode(kind))
	case github.KindInvalid:
		return targetOutcome{status: "failed", code: "github_invalid", stop: apiErr.Status != 422}
	default:
		return targetOutcome{status: "unknown", code: "outcome_unknown", remainingCode: remainingCode, stop: true}
	}
}
