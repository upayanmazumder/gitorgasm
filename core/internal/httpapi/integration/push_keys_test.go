package integration_test

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
)

func TestPushSubscribeRejectsKeysOffTheCurve(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	h.server.Cfg.VAPID = &config.VAPID{PublicKey: "BP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A8"}
	h.srv = h.server.Handler()
	endpoint := "https://fcm.googleapis.com/fcm/send/acme-device"
	sub := func(p256dh, auth string) []byte {
		b, err := json.Marshal(map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": p256dh, "auth": auth}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if rec := h.do("POST", "/v1/notifications/subscriptions", alice, sub(testP256dh, testAuth), jsonHeaders()); rec.Code != http.StatusNoContent {
		t.Fatalf("valid subscription = %d %s", rec.Code, rec.Body)
	}
	offCurve := make([]byte, 65)
	offCurve[0] = 0x04
	for i := 1; i < len(offCurve); i++ {
		offCurve[i] = 1
	}
	for name, body := range map[string][]byte{
		"point off the curve": sub(base64.RawURLEncoding.EncodeToString(offCurve), testAuth),
		"short auth":          sub(testP256dh, base64.RawURLEncoding.EncodeToString(make([]byte, 8))),
	} {
		rec := h.do("POST", "/v1/notifications/subscriptions", alice, body, jsonHeaders())
		if rec.Code != http.StatusBadRequest || decode[apiError](t, rec).Error.Code != "invalid_subscription" {
			t.Fatalf("%s = %d %s, want 400 invalid_subscription", name, rec.Code, rec.Body)
		}
	}
	var p256dh string
	if err := h.pool.QueryRow(t.Context(), `SELECT p256dh FROM push_subscriptions WHERE endpoint = $1`, endpoint).Scan(&p256dh); err != nil {
		t.Fatal(err)
	}
	if p256dh != testP256dh {
		t.Fatalf("stored key = %q, want the valid registration unchanged", p256dh)
	}
}
