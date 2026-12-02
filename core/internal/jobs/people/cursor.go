package people

import (
	"fmt"
	"sort"

	peoplestore "github.com/upayanmazumder/gitorgasm/core/internal/store/people"
)

func advance(current peoplestore.Cursor, nextURL string, teams []peoplestore.Team) (peoplestore.Cursor, error) {
	if nextURL != "" {
		current.NextURL = nextURL
		current.PageNumber++
		return current, nil
	}
	next := peoplestore.Cursor{PageNumber: 1}
	switch current.Resource {
	case "teams":
		next.Resource = "members"
	case "members":
		next.Resource = "owners"
	case "owners", "team_repositories":
		index := sort.Search(len(teams), func(i int) bool { return teams[i].ID > current.TeamID })
		if index < len(teams) {
			team := teams[index]
			return peoplestore.Cursor{Resource: "team_members", TeamID: team.ID, TeamSlug: team.Slug, PageNumber: 1}, nil
		}
		next.Resource = "invitations"
	case "team_members":
		next.Resource, next.TeamID, next.TeamSlug = "team_maintainers", current.TeamID, current.TeamSlug
	case "team_maintainers":
		next.Resource, next.TeamID, next.TeamSlug = "team_repositories", current.TeamID, current.TeamSlug
	case "invitations":
		return peoplestore.Cursor{Resource: peoplestore.ResourceComplete}, nil
	default:
		return peoplestore.Cursor{}, fmt.Errorf("unknown people sync resource %q", current.Resource)
	}
	return next, nil
}
