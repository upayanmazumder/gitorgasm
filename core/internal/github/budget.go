package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// RateResource names a GitHub primary rate-limit resource, as reported in X-RateLimit-Resource.
// Each resource has its own window, so each has its own shared budget.
type RateResource string

const (
	ResourceCore    RateResource = "core"
	ResourceGraphQL RateResource = "graphql"
)

// InstallationRequestBudget coordinates installation-token requests across clients, separately for each resource.
// Reserve returns a retry delay when it did not admit a request. Observe settles an admitted reservation.
type InstallationRequestBudget interface {
	Reserve(ctx context.Context, installationID int64, resource RateResource) (generation int64, retryAfter time.Duration, err error)
	Observe(ctx context.Context, installationID int64, resource RateResource, generation int64, observation BudgetObservation) error
}

// BudgetObservation reports the primary window of the request's resource and a separate secondary retry deadline.
// A zero ResetAt or RetryUntil means the corresponding information was not available.
type BudgetObservation struct {
	ResetAt    time.Time
	Remaining  int64
	RetryUntil time.Time
}

// SetInstallationRequestBudget attaches the shared budget before the client is used concurrently.
func (c *Client) SetInstallationRequestBudget(budget InstallationRequestBudget) {
	c.budget = budget
}

// GetInstallationPage and QueryInstallation use this path: repository reads, discovery, people reads, and
// commit facts. App JWT (including token minting), OAuth, user, and public calls do not.
// check may classify a response that GitHub accepted at HTTP level, so settlement sees it.
func (c *Client) doInstallation(ctx context.Context, id int64, resource RateResource, op string, req *http.Request, out any, check func(http.Header) error) (http.Header, error) {
	if c.budget == nil {
		return c.doChecked(ctx, op, req, out, check)
	}
	generation, retryAfter, err := c.budget.Reserve(ctx, id, resource)
	if err != nil {
		err = fmt.Errorf("reserve GitHub installation request: %w", err)
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, &BudgetError{Err: err}
	}
	if retryAfter > 0 {
		return nil, &APIError{Operation: op, Kind: KindRateLimited, RetryAfter: retryAfter, Message: "installation requests paused"}
	}

	hdr, requestErr := c.doChecked(ctx, op, req, out, check)
	observed := installationObservation(hdr, requestErr, resource, c.now())
	// Account for the request even if the worker was cancelled after sending it.
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := c.budget.Observe(settleCtx, id, resource, generation, observed); err != nil {
		return nil, errors.Join(requestErr, &BudgetError{Err: fmt.Errorf("observe GitHub installation request: %w", err)})
	}
	return hdr, requestErr
}

func (c *Client) doChecked(ctx context.Context, op string, req *http.Request, out any, check func(http.Header) error) (http.Header, error) {
	hdr, err := c.do(ctx, op, "installation", req, out)
	if err == nil && check != nil {
		err = check(hdr)
	}
	return hdr, err
}

// GitHub identifies the primary resource and its window in the response and reports secondary
// delays with Retry-After. See https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api#exceeding-the-rate-limit
// and https://docs.github.com/en/graphql/overview/rate-limits-and-query-limits-for-the-graphql-api#exceeding-the-rate-limit.
func installationObservation(hdr http.Header, requestErr error, resource RateResource, now time.Time) BudgetObservation {
	var obs BudgetObservation
	var apiErr *APIError
	if errors.As(requestErr, &apiErr) && apiErr.Kind == KindUnauthorized {
		return obs // An invalid installation credential does not identify this installation's quota.
	}
	if r := hdr.Get("X-RateLimit-Resource"); r == "" || r == string(resource) {
		if remaining, err := strconv.ParseInt(hdr.Get("X-RateLimit-Remaining"), 10, 32); err == nil && remaining >= 0 {
			obs.ResetAt, obs.Remaining = rateLimitReset(hdr), remaining
		}
	}
	if apiErr != nil && apiErr.Kind == KindRateLimited {
		if retryUntil, ok := rateLimitRetryUntil(hdr, now); ok {
			obs.RetryUntil = retryUntil
		} else if hdr.Get("X-RateLimit-Remaining") != "0" || rateLimitReset(hdr).IsZero() {
			obs.RetryUntil = now.Add(time.Minute)
		}
	}
	return obs
}
