package integration_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestScoreQueryShowsLastResultWhileScoresUpdate(t *testing.T) {
	h, alice, bob, start, _ := newScoreFixture(t)
	headers := map[string]string{"Origin": appOrigin}
	query := fmt.Sprintf(`{"period":{"kind":"custom","start":%q,"end":%q},"filter":{"search":"alice"}}`,
		start.Format(time.RFC3339), start.Add(2*time.Hour).Format(time.RFC3339))
	type result struct {
		Stale bool `json:"stale"`
		Data  []struct {
			UserID int64 `json:"userId"`
		} `json:"data"`
	}
	if rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(query), headers); rec.Code != http.StatusOK || decode[result](t, rec).Stale {
		t.Fatalf("first query = %d %s", rec.Code, rec.Body)
	}
	h.exec(`UPDATE scoring_state SET generation=generation+1 WHERE installation_id IN (10, 20)`)

	rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(query), headers)
	got := decode[result](t, rec)
	if rec.Code != http.StatusOK || !got.Stale || len(got.Data) != 1 || got.Data[0].UserID != 7 {
		t.Fatalf("pending query should show the last result: %d %s", rec.Code, rec.Body)
	}
	other := `{"filter":{"search":"nobody"}}`
	if rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(other), headers); rec.Code != http.StatusServiceUnavailable || decode[adminError](t, rec).Error.Code != "scores_pending" {
		t.Fatalf("query without a stored result = %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/v1/organizations/globex/scores/query", bob, []byte(query), headers); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("another tenant must not reuse acme's result: %d %s", rec.Code, rec.Body)
	}
	if rec := h.do("POST", "/v1/organizations/acme/scores/export", alice, []byte(query), headers); rec.Code != http.StatusServiceUnavailable || decode[adminError](t, rec).Error.Code != "scores_pending" {
		t.Fatalf("export must not fall back to old scores: %d %s", rec.Code, rec.Body)
	}
	h.exec(`DELETE FROM user_installations WHERE installation_id=10`)
	if rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(query), headers); rec.Code != http.StatusNotFound {
		t.Fatalf("grant loss = %d %s", rec.Code, rec.Body)
	}
}
