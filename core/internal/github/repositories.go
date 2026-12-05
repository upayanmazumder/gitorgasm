package github

import (
	"context"
	"net/url"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// GetRepository calls GET /repos/{owner}/{repo} (repos/get), which includes parent for forks.
func (c *Client) GetRepository(ctx context.Context, installationID int64, owner, repo string) (models.Repository, error) {
	var out models.Repository
	_, err := c.GetInstallationPage(ctx, installationID, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo), "repos/get", &out)
	return out, err
}
