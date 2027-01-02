package integration_test

import (
	"net/http"
	"strings"
	"testing"
)

var scoreBodyEndpoints = []struct{ method, path string }{
	{http.MethodPost, "/v1/organizations/acme/scores/query"},
	{http.MethodPost, "/v1/organizations/acme/scores/export"},
	{http.MethodPut, "/v1/organizations/acme/scores/presets/week"},
}

func TestScoreBodiesRequireJSONMediaType(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	body := []byte(`{"period":{"kind":"preset","preset":"last7_days"}}`)
	for _, e := range scoreBodyEndpoints {
		for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded"} {
			rec := h.doInvalid(e.method, e.path, alice, body, map[string]string{"Origin": appOrigin, "Content-Type": contentType})
			if rec.Code != http.StatusUnsupportedMediaType || decode[apiError](t, rec).Error.Code != "invalid_request" {
				t.Errorf("%s %s with Content-Type %q = %d %s, want 415", e.method, e.path, contentType, rec.Code, rec.Body)
			}
		}
		rec := h.do(e.method, e.path, alice, body, map[string]string{"Origin": appOrigin, "Content-Type": "application/json; charset=utf-8"})
		if rec.Code < 200 || rec.Code > 299 {
			t.Errorf("%s %s with a JSON charset = %d %s, want 2xx", e.method, e.path, rec.Code, rec.Body)
		}
	}
}

func TestScoreBodiesRejectTrailingData(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	for _, e := range scoreBodyEndpoints {
		for _, body := range []string{
			`{"period":{"kind":"preset","preset":"last7_days"}}}`,
			`{"period":{"kind":"preset","preset":"last7_days"}}]`,
			`{"period":{"kind":"preset","preset":"last7_days"}} {}`,
			`{"period":{"kind":"preset","preset":"last7_days"}} 1`,
		} {
			rec := h.doRefused(e.method, e.path, alice, []byte(body), map[string]string{"Origin": appOrigin})
			if rec.Code != http.StatusBadRequest || decode[apiError](t, rec).Error.Code != "invalid_query" {
				t.Errorf("%s %s with body %q = %d %s, want 400 invalid_query", e.method, e.path, body, rec.Code, rec.Body)
			}
		}
		rec := h.do(e.method, e.path, alice, []byte("{\"period\":{\"kind\":\"preset\",\"preset\":\"last7_days\"}}\n\t "), map[string]string{"Origin": appOrigin})
		if rec.Code < 200 || rec.Code > 299 {
			t.Errorf("%s %s with trailing whitespace = %d %s, want 2xx", e.method, e.path, rec.Code, rec.Body)
		}
	}
}

func TestScoreBodiesReportTheSizeLimit(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	body := []byte(`{"filter":{"search":"` + strings.Repeat("a", 16<<10) + `"}}`)
	for _, e := range scoreBodyEndpoints {
		rec := h.doRefused(e.method, e.path, alice, body, map[string]string{"Origin": appOrigin})
		if rec.Code != http.StatusRequestEntityTooLarge || decode[apiError](t, rec).Error.Code != "request_too_large" {
			t.Errorf("%s %s with an oversized body = %d %s, want 413 request_too_large", e.method, e.path, rec.Code, rec.Body)
		}
	}
}
