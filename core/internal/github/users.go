package github

import (
	"context"
	"fmt"
	"net/http"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// GetAuthenticatedUser calls GET /user (users/get-authenticated) with a user access token.
func (c *Client) GetAuthenticatedUser(ctx context.Context, userToken string) (*models.User, error) {
	req, err := c.newRequest(ctx, http.MethodGet, "/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+userToken)
	var u models.User
	if _, err := c.do(ctx, "users/get-authenticated", "user", req, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// ListUserInstallations calls GET /user/installations (apps/list-installations-for-authenticated-user), the tenant authorization source.
func (c *Client) ListUserInstallations(ctx context.Context, userToken string) ([]models.Installation, error) {
	var all []models.Installation
	next := "/user/installations?per_page=100"
	seen := make(map[string]struct{})
	for pages := 0; next != ""; pages++ {
		if pages >= maxPaginationPages {
			return nil, fmt.Errorf("pagination exceeded %d pages for apps/list-installations-for-authenticated-user", maxPaginationPages)
		}
		if _, dup := seen[next]; dup {
			return nil, fmt.Errorf("pagination cycle detected for apps/list-installations-for-authenticated-user")
		}
		seen[next] = struct{}{}
		req, err := c.newRequest(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+userToken)
		var page struct {
			Installations *[]models.Installation `json:"installations"`
		}
		hdr, err := c.do(ctx, "apps/list-installations-for-authenticated-user", "user", req, &page)
		if err != nil {
			return nil, err
		}
		// A missing or null list is not an empty one; accepting it would drop valid grants.
		if page.Installations == nil {
			return nil, &APIError{Operation: "apps/list-installations-for-authenticated-user", Kind: KindTransient, Message: "invalid installation list response"}
		}
		all = append(all, *page.Installations...)
		if next, err = pageLink("apps/list-installations-for-authenticated-user", hdr); err != nil {
			return nil, err
		}
	}
	return all, nil
}
