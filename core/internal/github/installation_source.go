package github

import "context"

// InstallationAPI sends requests with one installation's token.
type InstallationAPI struct {
	c  *Client
	id int64
}

// Installation binds the client to an installation for the contributions collector.
func (c *Client) Installation(id int64) InstallationAPI { return InstallationAPI{c: c, id: id} }

// GetPage decodes an installation-authenticated GET and returns its next link.
func (a InstallationAPI) GetPage(ctx context.Context, path, operation string, dst any) (string, error) {
	return a.c.GetInstallationPage(ctx, a.id, path, operation, dst)
}

// QueryPartial runs one installation-authenticated GraphQL query.
func (a InstallationAPI) QueryPartial(ctx context.Context, operation, query string, variables map[string]any, data any, ignore func(errType string, path []any) bool) error {
	return a.c.QueryInstallationPartial(ctx, a.id, operation, query, variables, data, ignore)
}
