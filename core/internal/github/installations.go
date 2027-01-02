package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

const maxPaginationPages = 1000

// GetInstallation calls GET /app/installations/{installation_id} (apps/get-installation).
func (c *Client) GetInstallation(ctx context.Context, id int64) (*models.Installation, error) {
	token, err := c.appJWT()
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodGet, "/app/installations/"+strconv.FormatInt(id, 10), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var inst models.Installation
	if _, err := c.do(ctx, "apps/get-installation", "app", req, &inst); err != nil {
		return nil, err
	}
	return &inst, nil
}

// GetRepositoryInstallation calls GET /repos/{owner}/{repo}/installation (apps/get-repo-installation).
// A redirect, such as one GitHub may send for a renamed repository, is followed only on the API host.
func (c *Client) GetRepositoryInstallation(ctx context.Context, owner, repo string) (*models.Installation, error) {
	token, err := c.appJWT()
	if err != nil {
		return nil, err
	}
	req, err := c.newRequest(ctx, http.MethodGet, "/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/installation", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	var inst models.Installation
	if _, err := c.do(ctx, "apps/get-repo-installation", "app", req, &inst); err != nil {
		return nil, err
	}
	return &inst, nil
}

// ListInstallationRepositories pages GET /installation/repositories (apps/list-repos-accessible-to-installation).
// Offset pages are not a snapshot: missing fields, a changing total, a repeated repository or more
// repositories than the total is an error. complete is false when every page agreed on a total but
// fewer repositories were listed, so the caller must not treat an unlisted repository as removed.
func (c *Client) ListInstallationRepositories(ctx context.Context, id int64, fn func([]models.Repository) error) (complete bool, err error) {
	const op = "apps/list-repos-accessible-to-installation"
	next := "/installation/repositories?per_page=100"
	seen := make(map[string]struct{})
	repositories := make(map[int64]struct{})
	total := -1
	for pages := 0; next != ""; pages++ {
		if pages >= maxPaginationPages {
			return false, fmt.Errorf("pagination exceeded %d pages for %s", maxPaginationPages, op)
		}
		if _, dup := seen[next]; dup {
			return false, fmt.Errorf("pagination cycle detected for %s", op)
		}
		seen[next] = struct{}{}
		var page struct {
			TotalCount   *int                 `json:"total_count"`
			Repositories *[]models.Repository `json:"repositories"`
		}
		following, err := c.GetInstallationPage(ctx, id, next, op, &page)
		if err != nil {
			return false, err
		}
		if page.TotalCount == nil || page.Repositories == nil {
			return false, inventoryChanged(op, "invalid repository list response")
		}
		if total >= 0 && *page.TotalCount != total {
			return false, inventoryChanged(op, "repository list changed during pagination")
		}
		total = *page.TotalCount
		for _, r := range *page.Repositories {
			if _, dup := repositories[r.ID]; dup {
				return false, inventoryChanged(op, "repository list changed during pagination")
			}
			repositories[r.ID] = struct{}{}
		}
		if len(repositories) > total {
			return false, inventoryChanged(op, "repository list changed during pagination")
		}
		if err := fn(*page.Repositories); err != nil {
			return false, err
		}
		next = following
	}
	return len(repositories) == total, nil
}

// inventoryChanged is retryable: a later read can return a complete, consistent list.
func inventoryChanged(op, message string) error {
	return &APIError{Operation: op, Kind: KindTransient, Message: message}
}
