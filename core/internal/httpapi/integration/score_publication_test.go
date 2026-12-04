package integration_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
)

func TestScoresLabelOnlyDisplayedProvisionalSnapshot(t *testing.T) {
	h := newHarness(t)
	alice := h.seedTenant(1, "acme", 100, 10, "api")
	const path = "/v1/organizations/acme/scores"
	h.exec(`INSERT INTO scoring_state (installation_id, generation, scored_generation, last_ingested_at, input_version, data_as_of)
		VALUES (10, 1, 1, now(), 2, now());
		INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES (10, 1, 'default', '{"contributors":[],"repositories":[],"teams":[]}');
		UPDATE scoring_state SET generation=2, input_provisional=true WHERE installation_id=10;`)

	read := func(installationGeneration, snapshotGeneration int64, provisional bool) {
		t.Helper()
		rec := h.do(http.MethodGet, path, alice, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("default scores = %d %s", rec.Code, rec.Body)
		}
		result := decode[struct {
			Provisional *bool `json:"provisional"`
			Fresh       bool  `json:"fresh"`
			State       struct {
				Generation       int64 `json:"generation"`
				ScoredGeneration int64 `json:"scored_generation"`
			} `json:"state"`
		}](t, rec)
		if result.State.Generation != installationGeneration || result.State.ScoredGeneration != snapshotGeneration ||
			provisional != (result.Provisional != nil && *result.Provisional) || !provisional && result.Provisional != nil ||
			result.Fresh != (installationGeneration == snapshotGeneration && !provisional) {
			t.Fatalf("wrong snapshot label or freshness: %s", rec.Body)
		}
	}
	read(2, 1, false)
	bucket := queue.ProvisionalScoreBucketEnd(time.Now())
	h.exec(`UPDATE scoring_state SET provisional_bucket=$1 WHERE installation_id=10`, bucket)
	client, err := queue.NewInsertClient(h.api)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Insert(t.Context(), queue.ScoreProvisional{InstallationID: 10, Bucket: bucket}, nil); err != nil {
		t.Fatal(err)
	}
	processing, _ := readProcessing(t, h, alice)
	assertStage(t, processing.Scoring, "queued", &bucket)
	h.exec(`INSERT INTO score_snapshots (installation_id, generation, query_key, result, provisional, data_as_of)
		VALUES (10, 2, 'default', '{"contributors":[],"repositories":[],"teams":[]}', true, now());
		UPDATE scoring_state SET scored_generation=2 WHERE installation_id=10;`)
	read(2, 2, true)
	for _, endpoint := range []string{"/query", "/export"} {
		rec := h.do(http.MethodPost, path+endpoint, alice, []byte(`{}`), map[string]string{"Origin": appOrigin})
		if rec.Code != http.StatusServiceUnavailable || decode[adminError](t, rec).Error.Code != "scores_pending" {
			t.Fatalf("custom endpoint treated partial inputs as final: %s = %d %s", endpoint, rec.Code, rec.Body)
		}
	}
	h.exec(`UPDATE scoring_state SET generation=3,input_provisional=false WHERE installation_id=10;`)
	read(3, 2, true)
	h.exec(`INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES (10, 3, 'default', '{"contributors":[],"repositories":[],"teams":[]}');
		UPDATE scoring_state SET scored_generation=3 WHERE installation_id=10;`)
	read(3, 3, false)
}
