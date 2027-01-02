// Package github wraps REST endpoints verified against github/rest-api-description v2.1.0.
// GraphQL fields are verified against the public schema on docs.github.com.
package github

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"golang.org/x/sync/singleflight"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

// ErrRedirectRefused marks a redirect the client would not follow, so the redirected request was never sent.
var ErrRedirectRefused = errors.New("redirect refused")

// Client calls GitHub with App, installation, or user credentials.
type Client struct {
	cfg    *config.GitHub
	http   *http.Client
	now    func() time.Time
	budget InstallationRequestBudget

	mu     sync.Mutex
	tokens map[int64]installationToken
	jwt    installationToken  // App JWT, reused until shortly before it expires
	mint   singleflight.Group // one token request per installation at a time
}

// New builds an OpenTelemetry-instrumented GitHub client.
func New(cfg *config.GitHub) *Client {
	base, _ := url.Parse(cfg.APIBaseURL)
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout:   cfg.RequestTimeout,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if redirectsRefused(req.Context()) {
					return http.ErrUseLastResponse
				}
				if len(via) >= 10 {
					return fmt.Errorf("%w: stopped after %d redirects", ErrRedirectRefused, len(via))
				}
				if base == nil || req.URL.Scheme != base.Scheme || req.URL.Host != base.Host {
					return fmt.Errorf("%w: outside %s", ErrRedirectRefused, cfg.APIBaseURL)
				}
				// A chain that started under the API base URL stays under its path; other endpoints keep the origin rule.
				if underBase(base, via[0].URL) && !underBase(base, req.URL) {
					return fmt.Errorf("%w: outside %s", ErrRedirectRefused, cfg.APIBaseURL)
				}
				return nil
			},
		},
		now:    time.Now,
		tokens: make(map[int64]installationToken),
	}
}
