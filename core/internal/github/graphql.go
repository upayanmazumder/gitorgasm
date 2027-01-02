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
	Path    []any  `json:"path"`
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
	return c.QueryInstallationPartial(ctx, installationID, operation, query, variables, data, nil)
}

// QueryInstallationPartial is QueryInstallation that drops errors for which ignore reports true when
// GitHub also returned data, so one missing aliased object does not fail the whole query.
func (c *Client) QueryInstallationPartial(ctx context.Context, installationID int64, operation, query string, variables map[string]any, data any, ignore func(errType string, path []any) bool) error {
	body, err := json.Marshal(struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables,omitempty"`
	}{Query: query, Variables: variables})
	if err != nil {
		return err
	}
	var response graphQLResponse
	for attempt := 0; ; attempt++ {
		token, err := c.installationToken(ctx, installationID)
		if err != nil {
			return credentialFailure(ctx, err)
		}
		req, err := c.newRequest(ctx, http.MethodPost, "/graphql", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		response = graphQLResponse{}
		_, err = c.doInstallation(ctx, installationID, ResourceGraphQL, operation, req, &response, func(hdr http.Header) error {
			return response.failure(operation, hdr, ignore, c.now())
		})
		if attempt == 0 && IsKind(err, KindUnauthorized) {
			c.forgetToken(installationID, token)
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	return decodeGraphQLData(operation, response, data)
}

// failure classifies the errors of a decoded response, first dropping those that ignore accepts
// when GitHub also returned data.
func (r *graphQLResponse) failure(operation string, hdr http.Header, ignore func(errType string, path []any) bool, now time.Time) error {
	errs := r.Errors
	if ignore != nil && len(r.Data) != 0 && !bytes.Equal(r.Data, []byte("null")) {
		errs = errs[:0:0]
		for _, e := range r.Errors {
			if !ignore(e.Type, e.Path) {
				errs = append(errs, e)
			}
		}
	}
	return graphQLFailure(operation, hdr, errs, now)
}

// decodeGraphQLData unwraps a successful envelope into data.
func decodeGraphQLData(operation string, response graphQLResponse, data any) error {
	if len(response.Data) == 0 || bytes.Equal(response.Data, []byte("null")) {
		return &APIError{Operation: operation, Status: http.StatusOK, Kind: KindInvalid, Message: "graphql response missing data", Malformed: true}
	}
	if err := json.Unmarshal(response.Data, data); err != nil {
		return &APIError{Operation: operation, Status: http.StatusOK, Kind: KindInvalid, Message: "invalid response data", Err: err, Malformed: true}
	}
	return nil
}

// graphQLFailure classifies errors that GitHub returns with HTTP 200. An exhausted primary limit has
// x-ratelimit-remaining 0, and a secondary limit can arrive as 200. See
// https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api#exceeding-the-rate-limit.
// The most severe error type wins. Upstream messages stay out of the returned error.
func graphQLFailure(operation string, hdr http.Header, errs []graphQLError, now time.Time) error {
	if len(errs) == 0 {
		return nil
	}
	limited := hdr.Get("X-RateLimit-Remaining") == "0"
	worst := KindInvalid
	for _, e := range errs {
		kind := graphQLErrorKind(e.Type)
		if kind == KindRateLimited || strings.Contains(strings.ToLower(e.Message), "rate limit") {
			limited = true
		}
		if graphQLSeverity(kind) > graphQLSeverity(worst) {
			worst = kind
		}
	}
	if limited {
		return &APIError{Operation: operation, Status: http.StatusOK, Kind: KindRateLimited, RetryAfter: rateLimitDelay(hdr, now), Message: "graphql rate limit"}
	}
	return &APIError{Operation: operation, Status: http.StatusOK, Kind: worst, Message: "graphql query returned errors"}
}

func graphQLErrorKind(errType string) ErrorKind {
	switch errType {
	case "RATE_LIMITED":
		return KindRateLimited
	case "NOT_FOUND":
		return KindNotFound
	case "FORBIDDEN":
		return KindForbidden
	case "", "INTERNAL", "INTERNAL_SERVER_ERROR", "SERVICE_UNAVAILABLE", "TIMEOUT":
		return KindTransient
	default:
		return KindInvalid
	}
}

// graphQLSeverity orders kinds: rate limited > transient > forbidden > not found > invalid.
func graphQLSeverity(kind ErrorKind) int {
	switch kind {
	case KindRateLimited:
		return 4
	case KindTransient:
		return 3
	case KindForbidden:
		return 2
	case KindNotFound:
		return 1
	default:
		return 0
	}
}
