package github

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func (c *Client) OrganizationMembership(ctx context.Context, token, org string) (*models.Membership, error) {
	const op = "orgs/get-membership-for-authenticated-user"
	if !validAdministrationSegments(org) {
		return nil, invalidAdministrationArgument(op)
	}
	var out models.Membership
	_, err := c.administrationRequest(ctx, op, http.MethodGet, "/user/memberships/orgs/"+org, token, nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UserByLogin(ctx context.Context, token, login string) (*models.User, error) {
	const op = "users/get-by-username"
	if !validAdministrationSegments(login) {
		return nil, invalidAdministrationArgument(op)
	}
	var out models.User
	_, err := c.administrationRequest(ctx, op, http.MethodGet, "/users/"+login, token, nil, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func administrationPage(page int) (url.Values, bool) {
	if page < 1 || page > 10000 {
		return nil, false
	}
	return url.Values{"page": {strconv.Itoa(page)}, "per_page": {strconv.Itoa(administrationPageSize)}}, true
}

// SearchUsersPage calls search/users without authentication, as required by GitHub.
// q is the handler-validated public user query, including its fixed type:user restriction.
// It fetches exactly one page and never follows upstream pagination URLs.
func (c *Client) SearchUsersPage(ctx context.Context, q string, page int) ([]models.DirectoryUser, bool, bool, error) {
	const op = "search/users"
	query, ok := administrationPage(page)
	if !ok || q == "" || len(q) > 128 {
		return nil, false, false, invalidAdministrationArgument(op)
	}
	query.Set("q", q)
	req, err := c.newRequest(ctx, http.MethodGet, "/search/users?"+query.Encode(), nil)
	if err != nil {
		return nil, false, false, err
	}
	var out struct {
		Items             []models.DirectoryUser `json:"items"`
		IncompleteResults bool                   `json:"incomplete_results"`
	}
	hdr, err := c.do(ctx, op, "public", req, &out)
	if err != nil {
		return nil, false, false, err
	}
	if out.Items == nil {
		out.Items = []models.DirectoryUser{}
	}
	next, err := pageLink(op, hdr)
	if err != nil {
		return nil, false, false, err
	}
	return out.Items, next != "", out.IncompleteResults, nil
}
