package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestClassifyRateLimits(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	cases := []struct {
		name   string
		status int
		hdr    map[string]string
		body   string
		kind   ErrorKind
		wait   time.Duration
	}{
		{"retry-after without reset", 403, map[string]string{"Retry-After": "30", "X-RateLimit-Remaining": "0"}, `{}`, KindRateLimited, 30 * time.Second},
		{"retry-after zero clamps to one second", 429, map[string]string{"Retry-After": "0"}, `{}`, KindRateLimited, time.Second},
		{"retry-after caps at one hour", 429, map[string]string{"Retry-After": "86400"}, `{}`, KindRateLimited, time.Hour},
		{"honor a later primary reset", 429, map[string]string{"Retry-After": "30", "X-RateLimit-Remaining": "0", "X-RateLimit-Reset": strconv.FormatInt(now.Unix()+90, 10)}, `{}`, KindRateLimited, 91 * time.Second},
		{"honor a later secondary deadline", 403, map[string]string{"Retry-After": "120", "X-RateLimit-Remaining": "0", "X-RateLimit-Reset": strconv.FormatInt(now.Unix()+90, 10)}, `{}`, KindRateLimited, 120 * time.Second},
		{"primary limit waits for reset", 403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": strconv.FormatInt(now.Unix()+90, 10)}, `{}`, KindRateLimited, 91 * time.Second},
		{"secondary limit without headers waits a minute", 403, nil, `{"message":"You have exceeded a secondary rate limit"}`, KindRateLimited, time.Minute},
		{"429 is a rate limit", 429, nil, `{}`, KindRateLimited, time.Minute},
		{"plain 403 is a permission error", 403, map[string]string{"X-RateLimit-Remaining": "4999"}, `{"message":"Resource not accessible by integration"}`, KindForbidden, 0},
		{"401", 401, nil, `{}`, KindUnauthorized, 0},
		{"404", 404, nil, `{}`, KindNotFound, 0},
		{"502 is transient", 502, nil, `{}`, KindTransient, 0},
		{"422 is invalid", 422, nil, `{}`, KindInvalid, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: c.status, Header: http.Header{}}
			for k, v := range c.hdr {
				resp.Header.Set(k, v)
			}
			err := classify("op", resp, []byte(c.body), now)
			if err.Kind != c.kind || err.RetryAfter != c.wait {
				t.Fatalf("kind=%d wait=%s, want kind=%d wait=%s", err.Kind, err.RetryAfter, c.kind, c.wait)
			}
		})
	}
}

func TestNextLink(t *testing.T) {
	const next = "https://api.github.com/x?page=2"
	cases := []struct {
		name   string
		fields []string
		want   string
	}{
		{"quoted", []string{`<https://api.github.com/x?page=2>; rel="next", <https://api.github.com/x?page=5>; rel="last"`}, next},
		{"last page", []string{`<https://api.github.com/x?page=1>; rel="prev"`}, ""},
		{"no header", nil, ""},
		{"unquoted relation", []string{`<https://api.github.com/x?page=2>; rel=next`}, next},
		{"several relations", []string{`<https://api.github.com/x?page=2>; rel="last next"`}, next},
		{"relation case", []string{`<https://api.github.com/x?page=2>;REL="Next"`}, next},
		{"other parameters first", []string{`<https://api.github.com/x?page=2> ; title="a, b; rel=prev" ; rel="next"`}, next},
		{"later field", []string{`<https://api.github.com/x?page=5>; rel="last"`, `<https://api.github.com/x?page=2>; rel="next"`}, next},
		{"comma in target", []string{`<https://api.github.com/x?page=2&a=1,2>; rel="next"`}, "https://api.github.com/x?page=2&a=1,2"},
		{"first rel only", []string{`<https://api.github.com/x?page=2>; rel="prev"; rel="next"`}, ""},
		{"repeated target", []string{`<https://api.github.com/x?page=2>; rel="next"`, `<https://api.github.com/x?page=2>; rel=next`}, next},
		{"next relation prefix", []string{`<https://api.github.com/x?page=2>; rel="nextpage"`}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := nextLink(c.fields)
			if err != nil || got != c.want {
				t.Fatalf("next = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}

func TestNextLinkRejectsMalformedOrAmbiguousContinuation(t *testing.T) {
	for _, fields := range [][]string{
		{`https://api.github.com/x?page=2; rel="next"`},
		{`<https://api.github.com/x?page=2; rel="next"`},
		{`<https://api.github.com/x?page=2>; rel="next`},
		{`<https://api.github.com/x?page=2> rel="next"`},
		{`<https://api.github.com/x?page=2>; ="next"`},
		{`<https://api.github.com/x?page=2>; rel="next", garbage`},
		{`<https://api.github.com/x?page=2>; rel="next"`, `<https://api.github.com/x?page=3>; rel="next"`},
		{`<https://api.github.com/x?page=2>; rel`},
		{`<https://api.github.com/x?page=2>; rel=""`},
		{`<https://api.github.com/x?page=2>; rel=" "`},
		{`<https://api.github.com/x?page=2>`},
		{`<https://api.github.com/x?page=2>; title="next"`},
		{`<https://api.github.com/x?page=5>; rel="last", <https://api.github.com/x?page=2>`},
	} {
		if got, err := nextLink(fields); err == nil {
			t.Errorf("nextLink(%q) = %q, want an error", fields, got)
		}
	}
}

func TestPageLinkFailsThePageOnMalformedLink(t *testing.T) {
	hdr := http.Header{}
	hdr.Add("Link", `<https://api.github.com/x?page=2>; rel="next`)
	_, err := pageLink("repos/list", hdr)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != KindTransient || apiErr.Operation != "repos/list" {
		t.Fatalf("err = %v, want a transient invalid response", err)
	}
}

func TestLinksOutsideAPIHostAreRefused(t *testing.T) {
	c := New(&config.GitHub{APIBaseURL: "https://api.github.com", RequestTimeout: time.Second})
	if _, err := c.newRequest(t.Context(), "GET", "https://evil.example/installation/repositories", nil); err == nil {
		t.Fatal("followed a link to another host; the token would leak")
	}
	if _, err := c.newRequest(t.Context(), "GET", "https://api.github.com.evil.example/x", nil); err == nil {
		t.Fatal("followed a look-alike host")
	}
	if _, err := c.newRequest(t.Context(), "GET", ".evil.example/x", nil); err == nil {
		t.Fatal("accepted a schemeless host-suffix path")
	}
	if _, err := c.newRequest(t.Context(), "GET", "//evil.example/x", nil); err == nil {
		t.Fatal("accepted a protocol-relative path")
	}
	if _, err := c.newRequest(t.Context(), "GET", "https://api.github.com/installation/repositories?page=2", nil); err != nil {
		t.Fatalf("refused a valid link: %v", err)
	}
}

func TestRedirectOutsideAPIHostIsRefused(t *testing.T) {
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer outside.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, outside.URL+"/leak", http.StatusFound)
	}))
	defer api.Close()

	c := New(&config.GitHub{APIBaseURL: api.URL, RequestTimeout: time.Second})
	req, err := c.newRequest(t.Context(), http.MethodGet, "/redirect", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.do(t.Context(), "test", "app", req, nil); !errors.Is(err, ErrRedirectRefused) {
		t.Fatalf("redirect outside API host: %v, want ErrRedirectRefused", err)
	}
}

func TestVerifySignature(t *testing.T) {
	// Test vector from GitHub's "Validating webhook deliveries" documentation.
	secret, body := []byte("It's a Secret to Everybody"), []byte("Hello, World!")
	const valid = "sha256=757107ea0eb2509fc211221cce984b8a37570b6d7586c22c46f4379c8b043e17"
	if !VerifySignature(secret, body, valid) {
		t.Fatal("rejected the documented signature")
	}
	for _, h := range []string{"", "sha1=757107ea", "sha256=zz", valid[:len(valid)-2] + "00"} {
		if VerifySignature(secret, body, h) {
			t.Fatalf("accepted header %q", h)
		}
	}
	if VerifySignature([]byte("other"), body, valid) {
		t.Fatal("accepted a signature made with another secret")
	}
}

func TestTransportErrorKeepsContextCause(t *testing.T) {
	c := New(&config.GitHub{APIBaseURL: "http://127.0.0.1:1", WebBaseURL: "http://127.0.0.1:1"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:1/x", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.do(ctx, "test", "app", req, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != KindTransient {
		t.Fatalf("err = %v, want a transient APIError", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want it to match context.Canceled", err)
	}
}
