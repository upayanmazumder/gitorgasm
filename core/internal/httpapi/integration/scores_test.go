package integration_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestScorePeriodWithLeapBoundsMatchesOrdinaryEvents(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "api")
	h.exec(`INSERT INTO scoring_state(installation_id,generation,scored_generation,input_version,last_ingested_at,data_as_of)
		VALUES(10,1,1,3,'2017-01-02T00:00:00Z','2017-01-02T00:00:00Z');
		INSERT INTO contribution_events(installation_id,repository_id,event_id,user_id,user_login,kind,occurred_at,is_bot,source_scope)
		VALUES (10,10000,'before',7,'alice','commit','2016-12-31T23:59:59.750Z',false,'commits'),
		       (10,10000,'after',7,'alice','commit','2017-01-01T00:00:00.250Z',false,'commits')`)
	const next = "2017-01-01T00:00:00Z"
	for _, tc := range []struct {
		name, period, start, end string
		score                    int
	}{
		{"end", `{"end":"2016-12-31T23:59:60.500Z","kind":"custom","start":"2016-12-31T23:59:59Z"}`, "2016-12-31T23:59:59Z", next, 1},
		{"start", `{"end":"2017-01-01T00:00:01Z","kind":"custom","start":"2016-12-31T23:59:60.500Z"}`, next, "2017-01-01T00:00:01Z", 1},
		{"both", `{"end":"2016-12-31T23:59:60.900Z","kind":"custom","start":"2016-12-31T23:59:60.100Z"}`, next, next, 0},
		{"calendar preset", `{"as_of":"2016-12-31T23:59:60.500Z","kind":"preset","preset":"today"}`, "2016-12-31T00:00:00Z", next, 1},
		{"rolling preset", `{"as_of":"2016-12-31T23:59:60.500Z","kind":"preset","preset":"last7_days"}`, "2016-12-25T00:00:00.5Z", next, 1},
		{"ordinary fraction", `{"end":"2017-01-01T00:00:00.25Z","kind":"custom","start":"2016-12-31T23:59:59.75Z"}`, "2016-12-31T23:59:59.75Z", "2017-01-01T00:00:00.25Z", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`{"period":` + tc.period + `}`)
			rec := h.with(t).do(http.MethodPost, "/v1/organizations/acme/scores/query", session, body, jsonHeaders())
			if rec.Code != http.StatusOK {
				t.Fatalf("score query = %d %s", rec.Code, rec.Body)
			}
			got := decode[struct {
				scoredRows
				Period struct {
					Start string `json:"start"`
					End   string `json:"end"`
				} `json:"period"`
			}](t, rec)
			if got.Period.Start != tc.start || got.Period.End != tc.end {
				t.Errorf("period = %+v, want [%s, %s)", got.Period, tc.start, tc.end)
			}
			if tc.score == 0 && len(got.Data) != 0 ||
				tc.score != 0 && (len(got.Data) != 1 || got.Data[0].Score != float64(tc.score)) {
				t.Errorf("score rows = %+v, want score %d", got.Data, tc.score)
			}
			var events int
			err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE installation_id=10
				AND occurred_at >= $1::text::timestamptz AND occurred_at < $2::text::timestamptz`,
				got.Period.Start, got.Period.End).Scan(&events)
			if err != nil || events != tc.score {
				t.Errorf("PostgreSQL events in the published period = %d, %v; want %d", events, err, tc.score)
			}
			if tc.name == "ordinary fraction" {
				key := fmt.Sprintf("%x", sha256.Sum256(body))
				var stored int
				err := h.pool.QueryRow(t.Context(), `SELECT count(*) FROM score_snapshots
					WHERE installation_id=10 AND generation=1 AND query_key=$1 AND request_key=$1`, key).Scan(&stored)
				if err != nil || stored != 1 {
					t.Errorf("snapshots at the ordinary query's existing key = %d, %v; want 1", stored, err)
				}
			}
		})
	}
}

func TestScoreQueriesRespectTenantPeriodsAndGeneration(t *testing.T) {
	h, alice, _, start, publish := newScoreFixture(t)
	ctx := t.Context()
	if rec := h.do("GET", "/v1/organizations/globex/scores", alice, nil, nil); rec.Code != 404 {
		t.Fatalf("cross-org score = %d", rec.Code)
	}
	if rec := h.do("GET", "/v1/organizations/acme/scores", alice, nil, nil); rec.Code != 200 {
		t.Fatalf("default scores = %d %s", rec.Code, rec.Body)
	}
	query := fmt.Sprintf(`{"period":{"kind":"custom","start":%q,"end":%q},"filter":{"search":"alice"}}`, start.Format(time.RFC3339), start.Add(time.Hour).Format(time.RFC3339))
	rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(query), map[string]string{"Origin": appOrigin})
	if rec.Code != 200 {
		t.Fatalf("custom scores = %d %s", rec.Code, rec.Body)
	}
	var result struct {
		Data []struct {
			UserID int64 `json:"userId"`
			Counts struct {
				Commits uint32 `json:"commits"`
			} `json:"counts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || len(result.Data) != 1 || result.Data[0].UserID != 7 || result.Data[0].Counts.Commits != 1 {
		t.Fatalf("boundary or tenant result = %s, %v", rec.Body, err)
	}
	publish(10, 10000, 7, "alice", start, start.Add(30*time.Minute))
	rec = h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(query), map[string]string{"Origin": appOrigin})
	if rec.Code != 200 {
		t.Fatalf("fresh query = %d %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Data[0].Counts.Commits != 2 {
		t.Fatalf("new generation result = %s, %v", rec.Body, err)
	}

	// Key order does not create a second cache entry.
	reordered := fmt.Sprintf(`{"filter":{"search":"alice"},"period":{"end":%q,"start":%q,"kind":"custom"}}`, start.Add(time.Hour).Format(time.RFC3339), start.Format(time.RFC3339))
	if rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, []byte(reordered), map[string]string{"Origin": appOrigin}); rec.Code != 200 {
		t.Fatalf("reordered query = %d %s", rec.Code, rec.Body)
	}
	var snapshots int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = 10 AND query_key NOT IN ('default', 'public')`).Scan(&snapshots); err != nil || snapshots != 1 {
		t.Fatalf("custom snapshots = %d, %v; want 1", snapshots, err)
	}
}
