package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// InstallationRequestBudget coordinates installation-token REST requests across clients.
// Reserve returns a retry delay when it did not admit a request. Observe settles an admitted reservation.
type InstallationRequestBudget interface {
	Reserve(ctx context.Context, installationID int64) (generation int64, retryAfter time.Duration, err error)
	Observe(ctx context.Context, installationID, generation int64, observation BudgetObservation) error
}

// BudgetObservation reports a primary core window and a separate secondary retry deadline.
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

// Only GetInstallationPage uses this path: full and incremental repository reads, repository
// discovery, and people reads. App JWT (including token minting), OAuth, user, and public calls do not.
func (c *Client) doInstallation(ctx context.Context, id int64, op string, req *http.Request, out any) (http.Header, error) {
	if c.budget == nil {
		return c.do(ctx, op, "installation", req, out)
	}
	generation, retryAfter, err := c.budget.Reserve(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reserve GitHub installation request: %w", err)
	}
	if retryAfter > 0 {
		return nil, &APIError{Operation: op, Kind: KindRateLimited, RetryAfter: retryAfter, Message: "installation requests paused"}
	}

	hdr, requestErr := c.do(ctx, op, "installation", req, out)
	observed := installationObservation(hdr, requestErr, c.now())
	// Account for the request even if the worker was cancelled after sending it.
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err := c.budget.Observe(settleCtx, id, generation, observed); err != nil {
		return nil, errors.Join(requestErr, fmt.Errorf("observe GitHub installation request: %w", err))
	}
	return hdr, requestErr
}

// GitHub identifies the primary resource and its window in the response and reports secondary
// delays with Retry-After. See https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api#exceeding-the-rate-limit.
func installationObservation(hdr http.Header, requestErr error, now time.Time) BudgetObservation {
	var obs BudgetObservation
	var apiErr *APIError
	if errors.As(requestErr, &apiErr) && apiErr.Kind == KindUnauthorized {
		return obs // An invalid installation credential does not identify this installation's quota.
	}
	if resource := hdr.Get("X-RateLimit-Resource"); resource == "" || resource == "core" {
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
