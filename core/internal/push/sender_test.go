package push

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

// testSubscription carries the RFC 8291 example receiver keys, so encryption succeeds.
func testSubscription(endpoint string) Subscription {
	return Subscription{
		Endpoint: endpoint,
		P256dh:   "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		Auth:     "BTBZMqHH6r4Tts7J_aSIgg",
	}
}

// newTestSender builds a production sender. With srv it trusts the test certificate and lets the
// sender reach local test servers; the redirect policy stays the production one.
func newTestSender(t *testing.T, srv *httptest.Server) *Sender {
	t.Helper()
	s, err := NewSender(&config.VAPID{
		PublicKey:  "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8", // gitleaks:allow (public RFC example key, also in webpush_test.go)
		PrivateKey: "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw",                                             // gitleaks:allow (public RFC example key, also in webpush_test.go)
		Subject:    "mailto:ops@example.com",
	}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if srv != nil {
		s.allowed = func(string) bool { return true }
		s.http.Transport = srv.Client().Transport
	}
	return s
}

// counter is a test server that answers every request with status and counts the requests.
func counter(t *testing.T, status int, location string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if location != "" {
			w.Header().Set("Location", location)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

func TestSendAcceptsACreatedAnswer(t *testing.T) {
	srv, hits := counter(t, http.StatusCreated, "")
	if err := newTestSender(t, srv).Send(t.Context(), testSubscription(srv.URL+"/push/device"), Payload{Title: "t"}); err != nil {
		t.Fatalf("send = %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("requests = %d, want 1", hits.Load())
	}
}

func TestSendDoesNotFollowRedirects(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		target, targetHits := counter(t, http.StatusOK, "")
		srv, hits := counter(t, status, target.URL+"/elsewhere")
		err := newTestSender(t, srv).Send(t.Context(), testSubscription(srv.URL+"/push/device"), Payload{Title: "t"})
		if !errors.Is(err, ErrRedirected) {
			t.Fatalf("status %d: send = %v, want ErrRedirected", status, err)
		}
		if hits.Load() != 1 || targetHits.Load() != 0 {
			t.Fatalf("status %d: requests = %d to the endpoint and %d to the redirect target, want 1 and 0",
				status, hits.Load(), targetHits.Load())
		}
	}
}

func TestSendRefusesEndpointsOutsideThePushServices(t *testing.T) {
	srv, hits := counter(t, http.StatusCreated, "")
	err := newTestSender(t, nil).Send(t.Context(), testSubscription(srv.URL+"/push/device"), Payload{Title: "t"})
	if !errors.Is(err, ErrEndpoint) {
		t.Fatalf("send = %v, want ErrEndpoint", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("requests = %d, want 0", hits.Load())
	}
}

func TestServiceEndpoint(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc":                  true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc":   true,
		"https://wns2-par02p.notify.windows.com/w/?token=abc":      true,
		"https://web.push.apple.com/abc":                           true,
		"http://fcm.googleapis.com/fcm/send/abc":                   false,
		"https://fcm.googleapis.com:8443/fcm/send/abc":             false,
		"https://user@fcm.googleapis.com/fcm/send/abc":             false,
		"https://fcm.googleapis.com.example.com/fcm/send/abc":      false,
		"https://example.com/fcm.googleapis.com":                   false,
		"https://fcm.googleapis.com/" + string(make([]byte, 1100)): false,
	} {
		if got := ServiceEndpoint(raw); got != want {
			t.Errorf("ServiceEndpoint(%.60q) = %v, want %v", raw, got, want)
		}
	}
}
