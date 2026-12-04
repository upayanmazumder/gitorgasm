package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

// recordingBudget admits every request and remembers which resource each one settled.
type recordingBudget struct {
	reserved []RateResource
	observed []RateResource
	values   []BudgetObservation
}

func (b *recordingBudget) Reserve(_ context.Context, _ int64, resource RateResource) (int64, time.Duration, error) {
	b.reserved = append(b.reserved, resource)
	return 1, 0, nil
}

func (b *recordingBudget) Observe(_ context.Context, _ int64, resource RateResource, _ int64, observation BudgetObservation) error {
	b.observed = append(b.observed, resource)
	b.values = append(b.values, observation)
	return nil
}

// graphQLClient serves installation tokens and delegates every other request to handler.
func graphQLClient(t *testing.T, now time.Time, handler http.HandlerFunc) (*Client, *recordingBudget) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/installations/42/access_tokens" {
			_, _ = fmt.Fprintf(w, `{"token":"installation-token","expires_at":%q}`, now.Add(time.Hour).UTC().Format(time.RFC3339))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	c := New(&config.GitHub{AppID: 1, PrivateKey: key, APIBaseURL: srv.URL, RequestTimeout: time.Second})
	c.now = func() time.Time { return now }
	budget := &recordingBudget{}
	c.SetInstallationRequestBudget(budget)
	return c, budget
}

func queryAPIError(t *testing.T, err error) *APIError {
	t.Helper()
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("error = %v, want APIError", err)
	}
	return apiErr
}

func TestQueryInstallationDecodesDataAndSendsVariables(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	const query = `query Facts($owner: String!) { repository(owner: $owner, name: "repo") { name } }`
	var sent struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	c, budget := graphQLClient(t, now, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" || r.Header.Get("Authorization") != "Bearer installation-token" ||
			r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("request = %s %s authorization %q content-type %q", r.Method, r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type"))
		}
		if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
			t.Error(err)
		}
		w.Header().Set("X-RateLimit-Resource", "graphql")
		w.Header().Set("X-RateLimit-Remaining", "4999")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(time.Hour).Unix(), 10))
		_, _ = fmt.Fprint(w, `{"data":{"repository":{"name":"repo"}}}`)
	})
	var data struct {
		Repository struct{ Name string } `json:"repository"`
	}
	if err := c.QueryInstallation(t.Context(), 42, "graphql/test", query, map[string]any{"owner": "org"}, &data); err != nil {
		t.Fatal(err)
	}
	if data.Repository.Name != "repo" || sent.Query != query || sent.Variables["owner"] != "org" {
		t.Fatalf("data = %+v, sent = %+v", data, sent)
	}
	log := budget
	if len(log.reserved) != 1 || log.reserved[0] != ResourceGraphQL || len(log.observed) != 1 || log.observed[0] != ResourceGraphQL ||
		log.values[0].Remaining != 4999 || !log.values[0].ResetAt.Equal(now.Add(time.Hour+time.Second)) {
		t.Fatalf("budget log = %+v", log)
	}
}

func TestQueryInstallationRateLimitInBodyPausesGraphQLBudget(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	reset := now.Add(10 * time.Minute)
	c, budget := graphQLClient(t, now, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Resource", "graphql")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
		_, _ = fmt.Fprint(w, `{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded for installation ID 42."}]}`)
	})
	err := c.QueryInstallation(t.Context(), 42, "graphql/test", "query { viewer { login } }", nil, &struct{}{})
	apiErr := queryAPIError(t, err)
	if apiErr.Kind != KindRateLimited || apiErr.Status != http.StatusOK || apiErr.RetryAfter != 10*time.Minute+time.Second {
		t.Fatalf("error = %+v, want a rate limit that waits for the reset", apiErr)
	}
	log := budget
	if len(log.observed) != 1 || log.observed[0] != ResourceGraphQL || log.values[0].Remaining != 0 || !log.values[0].ResetAt.Equal(reset.Add(time.Second)) {
		t.Fatalf("budget log = %+v", log)
	}
}

func TestQueryInstallationSecondaryLimitInBodyWaitsOneMinute(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	c, budget := graphQLClient(t, now, func(w http.ResponseWriter, _ *http.Request) {
		// The primary window still has points. Its reset must not set the wait.
		w.Header().Set("X-RateLimit-Resource", "graphql")
		w.Header().Set("X-RateLimit-Remaining", "4000")
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(now.Add(40*time.Minute).Unix(), 10))
		_, _ = fmt.Fprint(w, `{"errors":[{"message":"You have exceeded a secondary rate limit."}]}`)
	})
	err := c.QueryInstallation(t.Context(), 42, "graphql/test", "query { viewer { login } }", nil, &struct{}{})
	apiErr := queryAPIError(t, err)
	if apiErr.Kind != KindRateLimited || apiErr.RetryAfter != time.Minute {
		t.Fatalf("error = %+v, want a one minute wait", apiErr)
	}
	log := budget
	if len(log.values) != 1 || !log.values[0].RetryUntil.Equal(now.Add(time.Minute)) {
		t.Fatalf("budget log = %+v, want a shared pause of one minute", log)
	}
}

func TestQueryInstallationErrorsWithoutRateSignalsAreInvalid(t *testing.T) {
	const upstream = "private upstream diagnostic"
	c, _ := graphQLClient(t, time.Unix(1_700_000_000, 0), func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "4999")
		_, _ = fmt.Fprintf(w, `{"data":{"repository":null},"errors":[{"type":"FORBIDDEN","message":%q}]}`, upstream)
	})
	err := c.QueryInstallation(t.Context(), 42, "graphql/test", "query { viewer { login } }", nil, &struct{}{})
	if apiErr := queryAPIError(t, err); apiErr.Kind != KindInvalid || apiErr.Status != http.StatusOK || strings.Contains(err.Error(), upstream) {
		t.Fatalf("error = %v (%+v), want an invalid result without the upstream message", err, apiErr)
	}
}

func TestQueryInstallationHTTPRateLimitKeepsClassification(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	c, budget := graphQLClient(t, now, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"message":"You have exceeded a secondary rate limit."}`)
	})
	err := c.QueryInstallation(t.Context(), 42, "graphql/test", "query { viewer { login } }", nil, &struct{}{})
	apiErr := queryAPIError(t, err)
	if apiErr.Kind != KindRateLimited || apiErr.Status != http.StatusForbidden || apiErr.RetryAfter != time.Minute {
		t.Fatalf("error = %+v, want a 403 rate limit that waits 60 seconds", apiErr)
	}
	if log := budget; len(log.values) != 1 || log.observed[0] != ResourceGraphQL || !log.values[0].RetryUntil.Equal(now.Add(time.Minute)) {
		t.Fatalf("budget log = %+v", log)
	}
}

func TestQueryInstallationRejectsMissingOrUndecodableData(t *testing.T) {
	for name, body := range map[string]string{
		"no data":   `{}`,
		"null data": `{"data":null}`,
		"wrong":     `{"data":{"repository":"not an object"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := graphQLClient(t, time.Unix(1_700_000_000, 0), func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, body) })
			var data struct {
				Repository struct{ Name string } `json:"repository"`
			}
			err := c.QueryInstallation(t.Context(), 42, "graphql/test", "query { viewer { login } }", nil, &data)
			if apiErr := queryAPIError(t, err); apiErr.Kind != KindInvalid || apiErr.Status != http.StatusOK {
				t.Fatalf("error = %v, want an invalid response", err)
			}
		})
	}
}
