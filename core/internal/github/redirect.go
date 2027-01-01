package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

type refuseRedirectsKey struct{}

// refuseRedirects marks a request whose caller inspects a redirect instead of following it.
func refuseRedirects(ctx context.Context) context.Context {
	return context.WithValue(ctx, refuseRedirectsKey{}, true)
}

func redirectsRefused(ctx context.Context) bool {
	refused, _ := ctx.Value(refuseRedirectsKey{}).(bool)
	return refused
}

// RedirectError reports a redirect that a read returned to its caller instead of following it.
type RedirectError struct {
	Operation string
	Status    int
	// Path is the target relative to the API base URL, or "" when the answer named no target on the API origin.
	Path string
}

func (e *RedirectError) Error() string {
	return fmt.Sprintf("github %s: redirected with status %d", e.Operation, e.Status)
}

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

// redirectError reads the target from Location, or from the body's url when Location is absent.
func (c *Client) redirectError(op string, resp *http.Response, body []byte) *RedirectError {
	target := resp.Header.Get("Location")
	if target == "" {
		var moved struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(body, &moved) == nil {
			target = moved.URL
		}
	}
	return &RedirectError{Operation: op, Status: resp.StatusCode, Path: c.apiPath(resp.Request.URL, target)}
}

// apiPath resolves target against the request and keeps it only when it stays under the API base URL.
func (c *Client) apiPath(request *url.URL, target string) string {
	base, err := url.Parse(c.cfg.APIBaseURL)
	if target == "" || err != nil || request == nil {
		return ""
	}
	u, err := request.Parse(target)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != base.Scheme || !strings.EqualFold(u.Host, base.Host) {
		return ""
	}
	path, ok := strings.CutPrefix(u.EscapedPath(), strings.TrimSuffix(base.EscapedPath(), "/"))
	if !ok || !strings.HasPrefix(path, "/") {
		return ""
	}
	return path
}

// GetObject decodes an installation-authenticated GET whose redirect is returned as *RedirectError.
func (a InstallationAPI) GetObject(ctx context.Context, path, operation string, dst any) error {
	_, err := a.c.GetInstallationPage(refuseRedirects(ctx), a.id, path, operation, dst)
	return err
}

// GetObject decodes a GET whose redirect is returned as *RedirectError.
func (a TokenAPI) GetObject(ctx context.Context, path, operation string, dst any) error {
	_, err := a.GetPage(refuseRedirects(ctx), path, operation, dst)
	return err
}
