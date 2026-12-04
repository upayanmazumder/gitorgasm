package github

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type graphQLError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// graphQLResponse is the JSON envelope of POST /graphql.
type graphQLResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []graphQLError  `json:"errors"`
}

// QueryInstallation runs one read-only GraphQL query with an installation token.
// Verified against docs.github.com/en/graphql and the public schema.
// It draws on the installation's graphql budget, which is separate from REST core.
func (c *Client) QueryInstallation(ctx context.Context, installationID int64, operation, query string, variables map[string]any, data any) error {
	token, err := c.installationToken(ctx, installationID)
	if err != nil {
		return err
	}
	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables,omitempty"`
	}{Query: query, Variables: variables})
	if err != nil {
		return err
	}
	req, err := c.newRequest(ctx, http.MethodPost, "/graphql", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	var response graphQLResponse
	_, err = c.doInstallation(ctx, installationID, ResourceGraphQL, operation, req, &response, func(hdr http.Header) error {
		return graphQLFailure(operation, hdr, response.Errors, c.now())
	})
	if err != nil {
		return err
	}
	if len(response.Data) == 0 || bytes.Equal(response.Data, []byte("null")) {
		return &APIError{Operation: operation, Status: http.StatusOK, Kind: KindInvalid, Message: "graphql response missing data"}
	}
	if err := json.Unmarshal(response.Data, data); err != nil {
		return &APIError{Operation: operation, Status: http.StatusOK, Kind: KindInvalid, Message: "decode: " + err.Error()}
	}
	return nil
}

// graphQLFailure classifies errors that GitHub returns with HTTP 200. An exhausted primary limit has
// x-ratelimit-remaining 0, and a secondary limit can arrive as 200. See
// https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api#exceeding-the-rate-limit.
// Upstream messages stay out of the returned error.
func graphQLFailure(operation string, hdr http.Header, errs []graphQLError, now time.Time) error {
	if len(errs) == 0 {
		return nil
	}
	limited := hdr.Get("X-RateLimit-Remaining") == "0"
	for _, e := range errs {
		if e.Type == "RATE_LIMITED" || strings.Contains(strings.ToLower(e.Message), "rate limit") {
			limited = true
		}
	}
	if limited {
		return &APIError{Operation: operation, Status: http.StatusOK, Kind: KindRateLimited, RetryAfter: rateLimitDelay(hdr, now), Message: "graphql rate limit"}
	}
	return &APIError{Operation: operation, Status: http.StatusOK, Kind: KindInvalid, Message: "graphql query returned errors"}
}
