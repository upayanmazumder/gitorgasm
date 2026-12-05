package github

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

// publicTokenCredential labels the rate-limit gauge for requests made with the server's public token.
const publicTokenCredential = "public_token"

// TokenAPI sends requests with a fixed token, such as a fine-grained PAT limited to public data.
// It has no installation budget; callers handle KindRateLimited themselves.
type TokenAPI struct {
	c     *Client
	token string
}

// WithToken binds the client to a bearer token.
func (c *Client) WithToken(token string) TokenAPI { return TokenAPI{c: c, token: token} }

// GetPage decodes a GET and returns its next link.
func (a TokenAPI) GetPage(ctx context.Context, path, operation string, dst any) (string, error) {
	req, err := a.c.newRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	hdr, err := a.c.do(ctx, operation, publicTokenCredential, req, dst)
	if err != nil {
		return "", err
	}
	return nextLink(hdr.Get("Link")), nil
}

// QueryPartial runs one read-only GraphQL query; see QueryInstallationPartial for ignore.
func (a TokenAPI) QueryPartial(ctx context.Context, operation, query string, variables map[string]any, data any, ignore func(errType string, path []any) bool) error {
	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables,omitempty"`
	}{Query: query, Variables: variables})
	if err != nil {
		return err
	}
	req, err := a.c.newRequest(ctx, http.MethodPost, "/graphql", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Content-Type", "application/json")
	var response graphQLResponse
	hdr, err := a.c.do(ctx, operation, publicTokenCredential, req, &response)
	if err != nil {
		return err
	}
	if err := response.failure(operation, hdr, ignore, a.c.now()); err != nil {
		return err
	}
	return decodeGraphQLData(operation, response, data)
}
