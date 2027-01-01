package github

import (
	"context"
	"fmt"
	"net/url"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// Organization calls GET /orgs/{org} (orgs/get).
func (a TokenAPI) Organization(ctx context.Context, login string) (models.PublicOrganization, error) {
	var out models.PublicOrganization
	_, err := a.GetPage(ctx, "/orgs/"+url.PathEscape(login), "orgs/get", &out)
	return out, err
}

// PublicRepositories returns the newest page of public repositories, most recently pushed first:
// GET /orgs/{org}/repos (repos/list-for-org) with type=public, sort=pushed, direction=desc.
func (a TokenAPI) PublicRepositories(ctx context.Context, org string) ([]models.Repository, error) {
	var out []models.Repository
	_, err := a.GetPage(ctx, "/orgs/"+url.PathEscape(org)+"/repos?type=public&sort=pushed&direction=desc&per_page=100", "repos/list-for-org", &out)
	return out, err
}

// PublicMemberCount counts public members with GET /orgs/{org}/public_members (orgs/list-public-members),
// following Link headers for at most maxPages pages. capped reports that more pages remained.
func (a TokenAPI) PublicMemberCount(ctx context.Context, org string, maxPages int) (count int, capped bool, err error) {
	path := "/orgs/" + url.PathEscape(org) + "/public_members?per_page=100"
	seen := make(map[string]struct{})
	for page := 0; path != ""; page++ {
		if page >= maxPages {
			return count, true, nil
		}
		if _, ok := seen[path]; ok {
			return 0, false, fmt.Errorf("github orgs/list-public-members: pagination loop")
		}
		seen[path] = struct{}{}
		var members []struct {
			ID int64 `json:"id"`
		}
		next, err := a.GetPage(ctx, path, "orgs/list-public-members", &members)
		if err != nil {
			return 0, false, err
		}
		count += len(members)
		path = next
	}
	return count, false, nil
}

// Releases calls GET /repos/{owner}/{repo}/releases (repos/list-releases), newest first, 100 per page.
// After each page more decides whether to read the next one; at most maxPages pages are read.
func (a TokenAPI) Releases(ctx context.Context, owner, repo string, maxPages int,
	more func(page []models.Release) (bool, error)) ([]models.Release, error) {
	path := fmt.Sprintf("/repos/%s/%s/releases?per_page=100", url.PathEscape(owner), url.PathEscape(repo))
	seen := make(map[string]struct{})
	var out []models.Release
	for page := 0; path != "" && page < maxPages; page++ {
		if _, ok := seen[path]; ok {
			return nil, fmt.Errorf("github repos/list-releases: pagination loop")
		}
		seen[path] = struct{}{}
		var releases []models.Release
		next, err := a.GetPage(ctx, path, "repos/list-releases", &releases)
		if err != nil {
			return nil, err
		}
		out = append(out, releases...)
		if ok, err := more(releases); err != nil || !ok {
			return out, err
		}
		path = next
	}
	return out, nil
}
