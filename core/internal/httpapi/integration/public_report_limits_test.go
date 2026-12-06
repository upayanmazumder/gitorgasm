package integration_test

import (
	"net/http"
	"strconv"
	"testing"
)

func TestPublicReportLimitIsPerNetworkSource(t *testing.T) {
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.server.Cfg.TrustCloudflareClientIP = true
	h.srv = h.server.Handler()
	post := func(login, ip string) (int, string) {
		rec := h.do("POST", "/v1/public/organizations/"+login+"/report", "", nil, map[string]string{"Origin": appOrigin, "CF-Connecting-IP": ip})
		return rec.Code, rec.Header().Get("Retry-After")
	}
	for i := range 5 {
		if code, _ := post("ghost"+strconv.Itoa(i), "203.0.113.10"); code != http.StatusAccepted {
			t.Fatalf("request %d = %d, want 202", i+1, code)
		}
	}
	if code, retry := post("ghost5", "203.0.113.10"); code != http.StatusTooManyRequests || retry == "" {
		t.Fatalf("sixth request from one source = %d Retry-After %q, want 429 with Retry-After", code, retry)
	}
	if code, _ := post("ghost6", "203.0.113.11"); code != http.StatusAccepted {
		t.Fatalf("request from another source = %d, want 202", code)
	}
}
