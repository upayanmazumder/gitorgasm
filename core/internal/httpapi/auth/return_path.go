package auth

import (
	"net/url"
	"strings"
)

const maxReturnPath = 512

// returnBase stands in for the app origin while a return path is resolved; only its path matters.
var returnBase = &url.URL{Scheme: "https", Host: "app.invalid", Path: "/"}

// validReturnPath accepts only same-origin absolute paths outside the API, so sign-in
// can never redirect to another site or into a JSON endpoint. It returns the resolved
// destination, dot segments removed, and the checks apply to that destination.
func validReturnPath(raw string) (*url.URL, bool) {
	if len(raw) < 1 || len(raw) > maxReturnPath || raw[0] != '/' {
		return nil, false
	}
	if strings.HasPrefix(raw, "//") || strings.HasPrefix(raw, `/\`) {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return nil, false
	}
	resolved := returnBase.ResolveReference(&url.URL{Path: u.Path})
	p := resolved.Path
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.Contains(p, `\`) {
		return nil, false
	}
	if p == "/api" || strings.HasPrefix(p, "/api/") {
		return nil, false
	}
	return &url.URL{Path: p, RawQuery: u.RawQuery}, true
}
