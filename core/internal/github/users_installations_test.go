package github

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestListUserInstallationsRejectsMissingListOnLaterPage(t *testing.T) {
	for name, tc := range map[string]struct {
		second string
		want   int
		ok     bool
	}{
		"absent":         {`{"total_count":1}`, 0, false},
		"null":           {`{"total_count":1,"installations":null}`, 0, false},
		"explicit empty": {`{"total_count":1,"installations":[]}`, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("page") == "2" {
					_, _ = w.Write([]byte(tc.second))
					return
				}
				w.Header().Set("Link", `<http://`+r.Host+`/user/installations?per_page=100&page=2>; rel="next"`)
				_, _ = w.Write([]byte(`{"total_count":1,"installations":[{"id":10,"account":{"id":100,"login":"acme","type":"Organization"}}]}`))
			}))
			defer srv.Close()
			c := New(&config.GitHub{APIBaseURL: srv.URL, RequestTimeout: time.Second})
			got, err := c.ListUserInstallations(t.Context(), "user-token")
			if !tc.ok {
				if !IsKind(err, KindTransient) || got != nil {
					t.Fatalf("got %v, %v; want a retryable error and no installations", got, err)
				}
				return
			}
			if err != nil || len(got) != tc.want {
				t.Fatalf("got %d installations, %v; want %d", len(got), err, tc.want)
			}
		})
	}
}
