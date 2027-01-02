package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// APIVersion is the REST API version header value that matches the pinned description.
const APIVersion = "2022-11-28"

const maxResponseBytes = 32 << 20

var (
	requestsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "gitorgasm_github_requests_total",
		Help: "GitHub API requests by operation and HTTP status class.",
	}, []string{"operation", "status"})
	rateRemaining = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "gitorgasm_github_rate_limit_remaining",
		Help: "Last observed x-ratelimit-remaining by credential kind and rate-limit resource.",
	}, []string{"credential", "resource"})
)

func (c *Client) do(ctx context.Context, op, credential string, req *http.Request, out any) (http.Header, error) {
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", APIVersion)
	req.Header.Set("User-Agent", "gitorgasm")
	resp, err := c.http.Do(req)
	if err != nil {
		requestsTotal.WithLabelValues(op, "error").Inc()
		return nil, &APIError{Operation: op, Kind: KindTransient, Message: transportReason(err), Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	requestsTotal.WithLabelValues(op, strconv.Itoa(resp.StatusCode/100)+"xx").Inc()
	if v, err := strconv.ParseFloat(resp.Header.Get("X-RateLimit-Remaining"), 64); err == nil {
		rateRemaining.WithLabelValues(credential, rateResourceLabel(resp.Header)).Set(v)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusForbidden {
			if failure := classify(op, resp, nil, c.now()); failure.Kind == KindRateLimited {
				return resp.Header, failure
			}
		}
		// Keep the status: a success whose body broke off may already have taken effect at GitHub.
		return resp.Header, &APIError{Operation: op, Status: resp.StatusCode, Kind: KindTransient, Message: transportReason(err), Err: err}
	}
	if isRedirect(resp.StatusCode) && redirectsRefused(req.Context()) {
		return resp.Header, c.redirectError(op, resp, body)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		if credential == "oauth" {
			var failure struct {
				Error string `json:"error"`
			}
			if json.Unmarshal(body, &failure) == nil && failure.Error != "" {
				oauth := oauthError(resp.StatusCode, failure.Error)
				classified := classify(op, resp, nil, c.now())
				if classified.Kind == KindRateLimited || resp.StatusCode >= 500 {
					oauth.Kind, oauth.RetryAfter = classified.Kind, classified.RetryAfter
				}
				return resp.Header, oauth
			}
			classified := classify(op, resp, nil, c.now())
			classified.Message = "oauth request failed"
			return resp.Header, classified
		}
		return resp.Header, classify(op, resp, body, c.now())
	}
	if out != nil {
		if err := json.Unmarshal(body, out); err != nil {
			if credential == "oauth" {
				return resp.Header, &APIError{Operation: op, Status: resp.StatusCode, Kind: KindTransient, Message: "invalid oauth response"}
			}
			return resp.Header, &APIError{Operation: op, Status: resp.StatusCode, Kind: KindInvalid, Message: "invalid response body", Err: err, Malformed: true}
		}
	}
	return resp.Header, nil
}

// rateResourceLabel keeps the gauge label bounded to the resources this client uses.
func rateResourceLabel(hdr http.Header) string {
	switch hdr.Get("X-RateLimit-Resource") {
	case "", string(ResourceCore):
		return string(ResourceCore)
	case string(ResourceGraphQL):
		return string(ResourceGraphQL)
	default:
		return "other"
	}
}

// newRequest confines absolute and relative paths to the API host so credentials cannot leak.
func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	base, err := url.Parse(c.cfg.APIBaseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return nil, fmt.Errorf("invalid API base URL %q", c.cfg.APIBaseURL)
	}
	var raw string
	switch {
	case strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://"):
		raw = path
	case strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//"):
		raw = c.cfg.APIBaseURL + path
	default:
		// Callers pass absolute paths, so any other target comes from a Link header.
		return nil, fmt.Errorf("refusing invalid API path %q: %w", path, ErrInvalidLink)
	}
	parsed, err := url.Parse(raw)
	if err != nil || !underBase(base, parsed) {
		return nil, fmt.Errorf("refusing to follow link outside %s: %w", c.cfg.APIBaseURL, ErrInvalidLink)
	}
	return http.NewRequestWithContext(ctx, method, raw, body)
}

// underBase reports whether u has the scheme and host of base and a path of whole segments under the base path.
// A "." or ".." segment, plain or percent-encoded, is refused, since a server can resolve it outside the base path.
func underBase(base, u *url.URL) bool {
	if u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) {
		return false
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	prefix := strings.TrimSuffix(base.EscapedPath(), "/")
	path := u.EscapedPath()
	return prefix == "" || path == prefix || strings.HasPrefix(path, prefix+"/")
}
