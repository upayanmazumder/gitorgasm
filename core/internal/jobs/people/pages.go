package people

import (
	"context"
	"fmt"
	"net/url"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	peoplestore "github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

// endpoint uses orgs/list-members, teams/list, teams/list-members-in-org,
// teams/list-repos-in-org and orgs/list-pending-invitations.
func endpoint(org string, cursor peoplestore.Cursor) (string, string, error) {
	base := "/orgs/" + url.PathEscape(org)
	team := base + "/teams/" + url.PathEscape(cursor.TeamSlug)
	switch cursor.Resource {
	case "teams":
		return base + "/teams?per_page=100", "teams/list", nil
	case "members":
		return base + "/members?role=all&per_page=100", "orgs/list-members", nil
	case "owners":
		return base + "/members?role=admin&per_page=100", "orgs/list-members", nil
	case "team_members":
		return team + "/members?role=all&per_page=100", "teams/list-members-in-org", nil
	case "team_maintainers":
		return team + "/members?role=maintainer&per_page=100", "teams/list-members-in-org", nil
	case "team_repositories":
		return team + "/repos?per_page=100", "teams/list-repos-in-org", nil
	case "invitations":
		return base + "/invitations?per_page=100", "orgs/list-pending-invitations", nil
	default:
		return "", "", fmt.Errorf("unknown people sync resource %q", cursor.Resource)
	}
}

func invalidResponse(operation string) error {
	return &github.APIError{Operation: operation, Kind: github.KindTransient, Message: "invalid directory response"}
}

// readList reads one directory list page. JSON null is invalid, so it cannot publish an empty list; [] is a valid empty page.
func readList[T any](ctx context.Context, gh *github.Client, id int64, path, operation string) ([]T, string, error) {
	var page *[]T
	next, err := gh.GetInstallationPage(ctx, id, path, operation, &page)
	if err != nil {
		return nil, "", err
	}
	if page == nil {
		return nil, "", invalidResponse(operation)
	}
	return *page, next, nil
}

func (w *Worker) readPage(ctx context.Context, id int64, org string, cursor peoplestore.Cursor) (any, string, error) {
	path, operation, err := endpoint(org, cursor)
	if err != nil {
		return nil, "", err
	}
	if cursor.NextURL != "" {
		path = cursor.NextURL
	}
	switch cursor.Resource {
	case "teams":
		page, next, err := readList[models.DirectoryTeam](ctx, w.GitHub, id, path, operation)
		if err != nil {
			return nil, "", err
		}
		rows := make([]peoplestore.Team, 0, len(page))
		for _, team := range page {
			if team.ID <= 0 || team.Slug == "" || team.Name == "" || (team.Privacy != "closed" && team.Privacy != "secret") {
				return nil, "", invalidResponse(operation)
			}
			rows = append(rows, peoplestore.Team{ID: team.ID, Slug: team.Slug, Name: team.Name,
				Description: team.Description, Privacy: team.Privacy})
		}
		return rows, next, nil
	case "members", "owners", "team_members", "team_maintainers":
		page, next, err := readList[models.DirectoryUser](ctx, w.GitHub, id, path, operation)
		if err != nil {
			return nil, "", err
		}
		role := "member"
		switch cursor.Resource {
		case "owners":
			role = "admin"
		case "team_maintainers":
			role = "maintainer"
		}
		rows := make([]peoplestore.Member, 0, len(page))
		for _, member := range page {
			if member.ID <= 0 || member.Login == "" {
				return nil, "", invalidResponse(operation)
			}
			rows = append(rows, peoplestore.Member{ID: member.ID, Login: member.Login, Role: role})
		}
		return rows, next, nil
	case "team_repositories":
		page, next, err := readList[models.DirectoryRepository](ctx, w.GitHub, id, path, operation)
		if err != nil {
			return nil, "", err
		}
		rows := make([]peoplestore.Repository, 0, len(page))
		for _, repo := range page {
			if repo.ID <= 0 {
				return nil, "", invalidResponse(operation)
			}
			rows = append(rows, peoplestore.Repository{ID: repo.ID})
		}
		return rows, next, nil
	case "invitations":
		page, next, err := readList[models.OrganizationInvitation](ctx, w.GitHub, id, path, operation)
		if err != nil {
			return nil, "", err
		}
		rows := make([]peoplestore.Invitation, 0, len(page))
		for _, invitation := range page {
			if invitation.ID <= 0 || invitation.Role == "" || invitation.CreatedAt.IsZero() || invitation.TeamCount < 0 ||
				(invitation.Login != nil && *invitation.Login == "") {
				return nil, "", invalidResponse(operation)
			}
			rows = append(rows, peoplestore.Invitation{ID: invitation.ID, InviteeLogin: invitation.Login,
				Role: invitation.Role, InvitedAt: invitation.CreatedAt, TeamCount: invitation.TeamCount})
		}
		return rows, next, nil
	default:
		return nil, "", fmt.Errorf("unknown people sync resource %q", cursor.Resource)
	}
}
