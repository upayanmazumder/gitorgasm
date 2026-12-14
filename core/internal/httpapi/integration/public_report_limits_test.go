package integration_test

import (
	"net/http"
	"strconv"
	"testing"
)

func newReportHarness(t *testing.T, trustForwarded bool) func(login, forwardedFor string) (int, string) {
	t.Helper()
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.server.Cfg.TrustForwardedClientIP = trustForwarded
	h.srv = h.server.Handler()
	return func(login, forwardedFor string) (int, string) {
		hdr := map[string]string{"Origin": appOrigin}
		if forwardedFor != "" {
			hdr["X-Forwarded-For"] = forwardedFor
		}
		rec := h.do("POST", "/v1/public/organizations/"+login+"/report", "", nil, hdr)
		return rec.Code, rec.Header().Get("Retry-After")
	}
}

func TestPublicReportLimitIsPerVisitor(t *testing.T) {
	post := newReportHarness(t, true)
	// Vercel puts the browser first. Later entries are proxies.
	for i := range 5 {
		if code, _ := post("ghost"+strconv.Itoa(i), "203.0.113.10, 198.51.100.7"); code != http.StatusAccepted {
			t.Fatalf("request %d = %d, want 202", i+1, code)
		}
	}
	if code, retry := post("ghost5", "203.0.113.10, 198.51.100.8"); code != http.StatusTooManyRequests || retry == "" {
		t.Fatalf("sixth request from one visitor = %d Retry-After %q, want 429 with Retry-After", code, retry)
	}
	if code, _ := post("ghost6", "203.0.113.11, 198.51.100.7"); code != http.StatusAccepted {
		t.Fatalf("request from another visitor = %d, want 202", code)
	}
}

// Without a trusted client address every visitor would share one bucket, so only the global limit applies.
func TestPublicReportLimitIsGlobalWhenVisitorIsUnknown(t *testing.T) {
	post := newReportHarness(t, false)
	for i := range 6 {
		if code, _ := post("ghost"+strconv.Itoa(i), "203.0.113.10"); code != http.StatusAccepted {
			t.Fatalf("request %d = %d, want 202: the header must be ignored when it is not trusted", i+1, code)
		}
	}
}

func TestPublicReportFailedCooldownReturns429WithRetryAfter(t *testing.T) {
	h := newHarness(t)
	h.server.Cfg.GitHubPublicToken = "token"
	h.srv = h.server.Handler()

	h.exec(`INSERT INTO public_reports (login_key, login, status, requested_at, finished_at, error_code)
		VALUES ('brokenorg', 'brokenorg', 'failed', now() - interval '2 minutes', now() - interval '1 minute', 'not_found')`)

	rec := h.do("POST", "/v1/public/organizations/brokenorg/report", "", nil, map[string]string{"Origin": appOrigin})
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("recent failed report = %d Retry-After %q, want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}

	h.exec(`UPDATE public_reports SET finished_at = now() - interval '10 minutes' WHERE login_key = 'brokenorg'`)
	rec = h.do("POST", "/v1/public/organizations/brokenorg/report", "", nil, map[string]string{"Origin": appOrigin})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expired cooldown = %d, want 202", rec.Code)
	}
}
