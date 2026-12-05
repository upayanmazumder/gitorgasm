package auth

import (
	"net/url"
	"strings"
)

const maxReturnPath = 512

// validReturnPath accepts only same-origin absolute paths outside the API, so sign-in
// can never redirect to another site or into a JSON endpoint.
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
	if strings.HasPrefix(u.Path, "/api/") {
		return nil, false
	}
	return u, true
}
