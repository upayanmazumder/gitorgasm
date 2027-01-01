package administration

import (
	"context"
	"errors"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

// writeTarget is called exactly once after final authorization and durable StartTarget.
func (w *Worker) writeTarget(ctx context.Context, op *adminstore.Execution, access *administration.Access, p preparedTarget) targetOutcome {
	var err error
	var membership *models.Membership
	var team *models.TeamResource
	switch op.Kind {
	case administration.KindInvite:
		err = w.GitHub.InviteOrganizationMember(ctx, access.Token, access.Organization, p.userID)
	case administration.KindTeamMembership:
		membership, err = w.GitHub.AddTeamMember(ctx, access.Token, access.Organization, p.team.Slug, p.login)
	case administration.KindOrganizationRole:
		membership, err = w.GitHub.SetOrganizationRole(ctx, access.Token, access.Organization, p.login, *op.Role)
	case administration.KindMemberRemoval:
		err = w.GitHub.RemoveOrganizationMember(ctx, access.Token, access.Organization, p.login)
	case administration.KindTeamMemberRemoval:
		err = w.GitHub.RemoveTeamMember(ctx, access.Token, access.Organization, p.team.Slug, p.login)
	case administration.KindInvitationCancellation:
		err = w.GitHub.CancelOrganizationInvitation(ctx, access.Token, access.Organization, p.invitationID)
	case administration.KindTeamCreate:
		team, err = w.GitHub.CreateOrganizationTeam(ctx, access.Token, access.Organization, p.changes)
	case administration.KindTeamUpdate:
		team, err = w.GitHub.UpdateOrganizationTeam(ctx, access.Token, access.Organization, p.team.Slug, p.changes)
	case administration.KindTeamDelete:
		err = w.GitHub.DeleteOrganizationTeam(ctx, access.Token, access.Organization, p.team.Slug)
	default:
		return unknown()
	}
	if err != nil {
		// Name collisions are prechecked; a 422 here is any validation failure, so only 409 is a conflict.
		if op.Kind == administration.KindTeamCreate || op.Kind == administration.KindTeamUpdate {
			var api *github.APIError
			if errors.As(err, &api) && api.Status == 409 {
				return terminal("failed", "team_conflict")
			}
		}
		return writeFailure(ctx, op.Kind, err)
	}
	switch op.Kind {
	case administration.KindTeamMembership:
		if membership != nil && membership.State == "active" {
			return terminal("succeeded", "team_member_added")
		}
		if membership != nil && membership.State == "pending" {
			return terminal("invited", "team_invitation_sent")
		}
	case administration.KindOrganizationRole:
		if membership != nil && membership.State != "active" {
			return targetOutcome{status: "unknown", code: "membership_changed", remainingCode: "membership_changed", stop: true}
		}
		if membership != nil && membership.State == "active" && membership.Role == *op.Role {
			return terminal("succeeded", "role_changed")
		}
	case administration.KindTeamCreate, administration.KindTeamUpdate:
		if !validTeam(team) || (p.team != nil && p.team.ID != team.ID) {
			return unknown()
		}
		out := p.prediction
		out.resultID, out.resultSlug = &team.ID, &team.Slug
		return out
	case administration.KindTeamDelete:
		out := p.prediction
		out.resultID, out.resultSlug = &p.team.ID, &p.team.Slug
		return out
	case administration.KindInvitationCancellation:
		out := p.prediction
		out.resultID = &p.invitationID
		return out
	default:
		return p.prediction
	}
	return unknown()
}
