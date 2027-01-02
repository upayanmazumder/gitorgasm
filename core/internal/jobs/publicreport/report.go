package publicreport

import (
	"cmp"
	"slices"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	analyticsstore "github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
)

const topContributorLimit = 10

// overview is the stored summary. Its JSON keys are the public API fields of the same name.
type overview struct {
	RepositoryCount     int                             `json:"repository_count"`
	RepositoriesScanned int                             `json:"repositories_scanned"`
	RepositoriesPartial int                             `json:"repositories_partially_scanned"`
	MemberCount         int                             `json:"member_count"`
	MemberCountCapped   bool                            `json:"member_count_capped"`
	ActiveContributors  int64                           `json:"active_contributors"`
	Counts              analyticsstore.Counts           `json:"counts"`
	TopContributors     []analyticsstore.TopContributor `json:"top_contributors"`
}

// buildOverview counts every collected event, bots included, as the installed analytics do.
func buildOverview(org models.PublicOrganization, covered coverage, members int, capped bool, events []models.Contribution) overview {
	type tally struct {
		count    int64
		login    string
		latestAt time.Time
	}
	counts := analyticsstore.EmptyCounts()
	byUser := make(map[int64]*tally)
	for _, e := range events {
		if _, known := counts[e.Kind]; known {
			counts[e.Kind]++
		}
		t := byUser[e.UserID]
		if t == nil {
			t = &tally{}
			byUser[e.UserID] = t
		}
		t.count++
		if !e.OccurredAt.Before(t.latestAt) {
			t.latestAt, t.login = e.OccurredAt, e.Login
		}
	}
	top := make([]analyticsstore.TopContributor, 0, len(byUser))
	for id, t := range byUser {
		top = append(top, analyticsstore.TopContributor{UserID: id, UserLogin: t.login, EventCount: t.count})
	}
	slices.SortFunc(top, func(a, b analyticsstore.TopContributor) int {
		if c := cmp.Compare(b.EventCount, a.EventCount); c != 0 {
			return c
		}
		return cmp.Compare(a.UserID, b.UserID)
	})
	if len(top) > topContributorLimit {
		top = top[:topContributorLimit]
	}
	return overview{
		RepositoryCount: org.PublicRepos, RepositoriesScanned: covered.complete, RepositoriesPartial: covered.partial,
		MemberCount: members, MemberCountCapped: capped,
		ActiveContributors: int64(len(byUser)), Counts: counts, TopContributors: top,
	}
}

// repositoryDocument is one listed public repository. Its keys are the public API fields.
type repositoryDocument struct {
	GitHubID    int64      `json:"github_id"`
	Name        string     `json:"name"`
	FullName    string     `json:"full_name"`
	Description *string    `json:"description"`
	Fork        bool       `json:"fork"`
	Archived    bool       `json:"archived"`
	Language    *string    `json:"language"`
	Stargazers  int        `json:"stargazers"`
	PushedAt    *time.Time `json:"pushed_at"`
}

func repositoryDocuments(repositories []models.Repository) []repositoryDocument {
	out := make([]repositoryDocument, 0, len(repositories))
	for _, r := range repositories {
		if r.Private {
			continue
		}
		out = append(out, repositoryDocument{
			GitHubID: r.ID, Name: r.Name, FullName: r.FullName, Description: r.Description, Fork: r.Fork,
			Archived: r.Archived, Language: r.Language, Stargazers: r.StargazersCount, PushedAt: r.PushedAt,
		})
	}
	return out
}
