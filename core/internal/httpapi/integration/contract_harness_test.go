package integration_test

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestContractHarnessRejects(t *testing.T) {
	const child = "GITORGASM_CONTRACT_HARNESS_CHILD"
	for _, tc := range []struct {
		name, want string
	}{
		{"unlisted_status", "returned 418, which its operation does not document"},
		{"304_body", "returned 304 with a body"},
		{"304_headers", "returned 304 without required header ETag"},
		{"score_body_media_type", "request violates the contract"},
		{"valid_sent_as_invalid", "is sent as invalid, but the contract accepts the request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// A harness failure is fatal, so observe it in a separate test process.
			if os.Getenv(child) == "" {
				bin, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.CommandContext(t.Context(), bin, "-test.run=^TestContractHarnessRejects$/^"+tc.name+"$")
				cmd.Env = append(os.Environ(), child+"=1")
				out, err := cmd.CombinedOutput()
				if err == nil || !strings.Contains(string(out), tc.want) {
					t.Fatalf("want a harness failure containing %q, got %v:\n%s", tc.want, err, out)
				}
				return
			}

			router, err := contractRouter()
			if err != nil {
				t.Fatal(err)
			}
			h := &harness{t: t, router: router, srv: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch tc.name {
				case "unlisted_status":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusTeapot)
					_, _ = w.Write([]byte(`{"error":{"code":"teapot","message":"unexpected status","request_id":"test"}}`))
				case "304_body":
					w.Header().Set("ETag", `W/"test"`)
					w.Header().Set("Cache-Control", "private, no-cache")
					w.Header().Set("Vary", "Cookie")
					w.WriteHeader(http.StatusNotModified)
					_, _ = w.Write([]byte(`{}`))
				case "304_headers":
					w.Header().Set("Cache-Control", "private, no-cache")
					w.Header().Set("Vary", "Cookie")
					w.WriteHeader(http.StatusNotModified)
				case "score_body_media_type", "valid_sent_as_invalid":
					t.Fatal("the harness sent the request")
				}
			})}
			if tc.name == "score_body_media_type" {
				h.do(http.MethodPost, "/v1/organizations/acme/scores/query", "session", []byte(`{}`),
					map[string]string{"Origin": appOrigin, "Content-Type": "text/plain"})
				return
			}
			if tc.name == "valid_sent_as_invalid" {
				h.doInvalid(http.MethodGet, "/v1/notifications?per_page=25", "session", nil, nil)
				return
			}
			h.do(http.MethodGet, "/v1/notifications", "session", nil, map[string]string{"If-None-Match": `W/"test"`})
		})
	}
}
