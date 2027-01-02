package contributions

import "context"

// API is the GitHub access a collection pass needs. An installation token and a public read-only
// token both satisfy it, so the same collector serves installed and public organizations.
type API interface {
	// GetPage decodes a GET into dst and returns the rel="next" link.
	GetPage(ctx context.Context, path, operation string, dst any) (next string, err error)
	// GetObject decodes a GET into dst and returns a redirect as *github.RedirectError instead of following it.
	GetObject(ctx context.Context, path, operation string, dst any) error
	// QueryPartial runs one GraphQL query; errors for which ignore reports true are dropped when data came back.
	QueryPartial(ctx context.Context, operation, query string, variables map[string]any, data any, ignore func(errType string, path []any) bool) error
}
