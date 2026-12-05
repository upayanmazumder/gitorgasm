package administration

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/upayanmazumder/gitorgasm/core/internal/administration"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	adminstore "github.com/upayanmazumder/gitorgasm/core/internal/store/administration"
)

type targetOutcome struct {
	status, code, remainingCode string
	stop                        bool
	resultID                    *int64
	resultSlug                  *string
}

func terminal(status, code string) targetOutcome { return targetOutcome{status: status, code: code} }

type preparedTarget struct {
	login                string
	userID, invitationID int64
	team                 *models.TeamResource
	changes              models.TeamChanges
	prediction           targetOutcome
}

// precheck is strictly read-only. Plans and executions use this same live preparation;
// a prepared write never carries authorization across pacing or the final owner recheck.
func (w *Worker) precheck(ctx context.Context, op *adminstore.Execution, access *administration.Access, target adminstore.TargetResult) (preparedTarget, targetOutcome, error) {
	var p preparedTarget
	if target.TargetKind == administration.TargetLogin {
		if target.Login == nil {
			return p, targetOutcome{}, errExecution
		}
		user, err := w.GitHub.UserByLogin(ctx, access.Token, *target.Login)
		if err != nil {
			return p, precheckFailure(err, "user_not_found"), nil
		}
		if user == nil || user.ID <= 0 || user.Login == "" {
			return p, unavailable(), nil
		}
		if user.Type != "User" {
			return p, terminal("failed", "not_a_user"), nil
		}
		p.login, p.userID = user.Login, user.ID
	}
	switch op.Kind {
	case administration.KindInvite, administration.KindMemberRemoval, administration.KindOrganizationRole:
		if op.Kind == administration.KindMemberRemoval && p.userID == access.Actor.GitHubID {
			return p, terminal("failed", "self_removal_forbidden"), nil
		}
		if op.Kind == administration.KindOrganizationRole && op.Role != nil && *op.Role == administration.RoleMember && p.userID == access.Actor.GitHubID {
			return p, terminal("failed", "self_demotion_forbidden"), nil
		}
		m, err := w.GitHub.MemberMembership(ctx, access.Token, access.Organization, p.login)
		if err != nil && !github.IsKind(err, github.KindNotFound) {
			return p, precheckFailure(err, "user_not_found"), nil
		}
		if err == nil && (m == nil || (m.State != "active" && m.State != "pending")) {
			return p, unavailable(), nil
		}
		switch op.Kind {
		case administration.KindInvite:
			if m != nil && m.State == "active" {
				return p, terminal("unchanged", "already_member"), nil
			}
			if m != nil && m.State == "pending" {
				return p, terminal("unchanged", "already_invited"), nil
			}
			p.prediction = terminal("invited", "invitation_sent")
		case administration.KindMemberRemoval:
			if m == nil {
				return p, terminal("unchanged", "not_member"), nil
			}
			if m.User != nil && m.User.ID == access.Actor.GitHubID {
				return p, terminal("failed", "self_removal_forbidden"), nil
			}
			p.prediction = terminal("succeeded", "member_removed")
		case administration.KindOrganizationRole:
			if op.Role == nil {
				return p, targetOutcome{}, errExecution
			}
			if m == nil || m.State != "active" {
				return p, terminal("failed", "active_member_required"), nil
			}
			if *op.Role == administration.RoleMember && m.User != nil && m.User.ID == access.Actor.GitHubID {
				return p, terminal("failed", "self_demotion_forbidden"), nil
			}
			if m.Role == *op.Role {
				return p, terminal("unchanged", "role_unchanged"), nil
			}
			p.prediction = terminal("succeeded", "role_changed")
		}
	case administration.KindTeamMembership, administration.KindTeamMemberRemoval:
		if op.TeamSlug == nil {
			return p, targetOutcome{}, errExecution
		}
		team, err := w.GitHub.OrganizationTeam(ctx, access.Token, access.Organization, *op.TeamSlug)
		if err != nil {
			out := precheckFailure(err, "team_not_found")
			out.stop = true
			return p, out, nil
		}
		if !validTeam(team) || team.Slug != *op.TeamSlug {
			return p, unavailable(), nil
		}
		p.team = team
		m, err := w.GitHub.TeamMembership(ctx, access.Token, access.Organization, team.Slug, p.login)
		if err != nil && !github.IsKind(err, github.KindNotFound) {
			return p, precheckFailure(err, "user_not_found"), nil
		}
		if err == nil && (m == nil || (m.State != "active" && m.State != "pending")) {
			return p, unavailable(), nil
		}
		if op.Kind == administration.KindTeamMemberRemoval {
			if m == nil {
				return p, terminal("unchanged", "not_team_member"), nil
			}
			// Explicit removal includes maintainers; unlike member-add it never rewrites their role.
			p.prediction = terminal("succeeded", "team_member_removed")
		} else {
			if m != nil {
				return p, terminal("unchanged", "already_team_member"), nil
			}
			member, err := w.GitHub.MemberMembership(ctx, access.Token, access.Organization, p.login)
			if err != nil && !github.IsKind(err, github.KindNotFound) {
				return p, precheckFailure(err, "user_not_found"), nil
			}
			if err == nil && (member == nil || (member.State != "active" && member.State != "pending")) {
				return p, unavailable(), nil
			}
			p.prediction = terminal("invited", "team_invitation_sent")
			if member != nil && member.State == "active" {
				p.prediction = terminal("succeeded", "team_member_added")
			}
		}
	case administration.KindInvitationCancellation:
		id, err := strconv.ParseInt(target.TargetRef, 10, 64)
		if err != nil || id <= 0 {
			return p, targetOutcome{}, errExecution
		}
		found := false
		// Exhaust the live list before trusting absence or issuing a write. Email-only
		// invitations have null logins and are identified solely by this org-scoped ID.
		for page := 1; ; page++ {
			invitations, next, err := w.GitHub.OrganizationInvitationsPage(ctx, access.Token, access.Organization, page)
			if err != nil {
				return p, precheckFailure(err, "organization_not_found"), nil
			}
			for _, invitation := range invitations {
				if invitation.ID <= 0 {
					return p, unavailable(), nil
				}
				if invitation.ID == id {
					found = true
				}
			}
			if !next {
				break
			}
		}
		if !found {
			return p, terminal("unchanged", "invitation_absent"), nil
		}
		p.invitationID = id
		p.prediction = terminal("succeeded", "invitation_cancelled")
	case administration.KindTeamCreate, administration.KindTeamUpdate, administration.KindTeamDelete:
		if op.Kind != administration.KindTeamCreate {
			team, err := w.GitHub.OrganizationTeam(ctx, access.Token, access.Organization, target.TargetRef)
			if github.IsKind(err, github.KindNotFound) && op.Kind == administration.KindTeamDelete {
				return p, terminal("unchanged", "team_not_found"), nil
			}
			if err != nil {
				return p, precheckFailure(err, "team_not_found"), nil
			}
			if !validTeam(team) || team.Slug != target.TargetRef {
				return p, unavailable(), nil
			}
			p.team = team
		}
		if op.Kind == administration.KindTeamDelete {
			p.prediction = terminal("succeeded", "team_deleted")
			break
		}
		var payload administration.TeamPayload
		if json.Unmarshal(op.Payload, &payload) != nil {
			return p, targetOutcome{}, errExecution
		}
		p.changes = models.TeamChanges{Name: payload.Name, Description: payload.Description, Privacy: payload.Privacy}
		if payload.Name != nil {
			for page := 1; ; page++ {
				teams, next, err := w.GitHub.OrganizationTeamsPage(ctx, access.Token, access.Organization, page)
				if err != nil {
					return p, precheckFailure(err, "team_not_found"), nil
				}
				for _, team := range teams {
					if team.ID <= 0 || team.Name == "" || team.Slug == "" {
						return p, unavailable(), nil
					}
					if strings.EqualFold(team.Name, *payload.Name) && (p.team == nil || team.ID != p.team.ID) {
						return p, terminal("failed", "team_conflict"), nil
					}
				}
				if !next {
					break
				}
			}
		}
		if op.Kind == administration.KindTeamCreate {
			p.prediction = terminal("succeeded", "team_created")
			break
		}
		description := ""
		if p.team.Description != nil {
			description = *p.team.Description
		}
		if (payload.Name == nil || *payload.Name == p.team.Name) && (payload.Description == nil || *payload.Description == description) &&
			(payload.Privacy == nil || *payload.Privacy == p.team.Privacy) {
			out := terminal("unchanged", "team_unchanged")
			out.resultID, out.resultSlug = &p.team.ID, &p.team.Slug
			return p, out, nil
		}
		p.prediction = terminal("succeeded", "team_updated")
	default:
		return p, targetOutcome{}, errExecution
	}
	return p, targetOutcome{}, nil
}

func validTeam(team *models.TeamResource) bool { return team != nil && team.ID > 0 && team.Slug != "" }
func unavailable() targetOutcome               { return targetOutcome{code: "github_unavailable", stop: true} }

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
		if op.Kind == administration.KindTeamCreate || op.Kind == administration.KindTeamUpdate {
			var api *github.APIError
			if errors.As(err, &api) && (api.Status == 409 || api.Status == 422) {
				return terminal("failed", "team_conflict")
			}
		}
		return writeFailure(ctx, err)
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

func writeFailure(ctx context.Context, err error) targetOutcome {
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
		return terminal("failed", "user_not_found")
	case github.KindInvalid:
		return targetOutcome{status: "failed", code: "github_invalid", stop: apiErr.Status != 422}
	default:
		return targetOutcome{status: "unknown", code: "outcome_unknown", remainingCode: remainingCode, stop: true}
	}
}
