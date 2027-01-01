package github

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestErrorTextUsesFixedVocabulary(t *testing.T) {
	const marker = "private-marker-7f3a"
	cases := []struct {
		name   string
		status int
		ctype  string
		body   string
		kind   ErrorKind
	}{
		{"json message", http.StatusUnprocessableEntity, "application/json", `{"message":"` + marker + `"}`, KindInvalid},
		{"plain body", http.StatusBadGateway, "text/html", "<html>" + marker + "</html>", KindTransient},
		{"forbidden", http.StatusForbidden, "application/json", `{"message":"` + marker + `"}`, KindForbidden},
		{"rate limit message", http.StatusForbidden, "application/json", `{"message":"API rate limit exceeded ` + marker + `"}`, KindRateLimited},
		{"bad success body", http.StatusOK, "application/json", `{"id":"` + marker, KindInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.ctype)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer api.Close()
			c := New(&config.GitHub{APIBaseURL: api.URL, RequestTimeout: time.Second})
			req, err := c.newRequest(t.Context(), http.MethodGet, "/repos/acme/repo?token="+marker, nil)
			if err != nil {
				t.Fatal(err)
			}
			var out struct {
				ID int `json:"id"`
			}
			_, err = c.do(t.Context(), "repos/get", "app", req, &out)
			if !IsKind(err, tc.kind) {
				t.Fatalf("err = %v, want kind %d", err, tc.kind)
			}
			if strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "acme") {
				t.Fatalf("error text carries response or URL content: %q", err.Error())
			}
			if !strings.HasPrefix(err.Error(), "github repos/get: status ") {
				t.Fatalf("error text = %q, want operation and status", err.Error())
			}
		})
	}
}

func TestTransportErrorTextOmitsURL(t *testing.T) {
	c := New(&config.GitHub{APIBaseURL: "http://127.0.0.1:1", RequestTimeout: time.Second})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://127.0.0.1:1/repos/acme/repo?token=private-marker", nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.do(t.Context(), "repos/get", "app", req, nil)
	if !IsKind(err, KindTransient) || strings.Contains(err.Error(), "acme") || strings.Contains(err.Error(), "private-marker") {
		t.Fatalf("err = %q, want a transient error without the URL", err)
	}
}
