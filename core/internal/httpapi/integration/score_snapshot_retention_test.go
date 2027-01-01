package integration_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type defaultBoard struct {
	Stale       bool `json:"stale"`
	Provisional bool `json:"provisional"`
	Period      struct {
		Start *time.Time `json:"start"`
		End   *time.Time `json:"end"`
	} `json:"period"`
	State struct {
		DataAsOf *time.Time `json:"data_as_of"`
	} `json:"state"`
	Data []struct {
		UserID int64   `json:"userId"`
		Score  float64 `json:"score"`
	} `json:"data"`
}

func (b defaultBoard) onlyAlice(score float64) bool {
	return len(b.Data) == 1 && b.Data[0].UserID == 7 && b.Data[0].Score == score
}

func (b defaultBoard) endsAt(at time.Time) bool {
	return b.Period.End != nil && b.Period.End.Equal(at) && b.Period.Start != nil && b.Period.Start.Equal(at.AddDate(0, 0, -30))
}

func scoredState(t *testing.T, h *harness) (int64, time.Time) {
	t.Helper()
	var generation int64
	var asOf time.Time
	if err := h.pool.QueryRow(t.Context(), `SELECT scored_generation, data_as_of FROM scoring_state WHERE installation_id = 10`).Scan(&generation, &asOf); err != nil {
		t.Fatal(err)
	}
	return generation, asOf
}

func TestDefaultQueryKeepsLastFinalBoardWhileProvisionalScoresPublish(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	ctx := t.Context()
	headers := map[string]string{"Origin": appOrigin}
	query := []byte(`{"period":{"kind":"preset","preset":"last30_days"}}`)
	final, finalAsOf := scoredState(t, h)
	if rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, query, headers); rec.Code != http.StatusOK ||
		decode[defaultBoard](t, rec).Stale || !decode[defaultBoard](t, rec).onlyAlice(2) {
		t.Fatalf("final default query = %d %s", rec.Code, rec.Body)
	}
	empty := json.RawMessage(`{"contributors":[],"repositories":[],"teams":[]}`)
	for i, generation := range []int64{final + 1, final + 2} {
		asOf := finalAsOf.Add(time.Duration(i+1) * time.Hour)
		h.exec(`UPDATE scoring_state SET generation = $1, data_as_of = $2, input_provisional = true WHERE installation_id = 10`, generation, asOf)
		if err := store.WithWorker(ctx, h.worker, 10, func(tx pgx.Tx) error {
			return scores.StoreWorkerProvisionalSnapshot(ctx, tx, 10, generation, asOf, empty)
		}); err != nil {
			t.Fatal(err)
		}
		rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, query, headers)
		got := decode[defaultBoard](t, rec)
		if rec.Code != http.StatusOK || !got.Stale || got.Provisional || !got.onlyAlice(2) || !got.endsAt(finalAsOf) {
			t.Fatalf("default query during provisional generation %d should show the last final board: %d %s", generation, rec.Code, rec.Body)
		}
		rec = h.do("GET", "/v1/organizations/acme/scores", alice, nil, nil)
		if got := decode[defaultBoard](t, rec); rec.Code != http.StatusOK || !got.Provisional || len(got.Data) != 0 || !got.endsAt(asOf) {
			t.Fatalf("member board should show provisional generation %d: %d %s", generation, rec.Code, rec.Body)
		}
		if rec := h.do("POST", "/v1/organizations/acme/scores/export", alice, query, headers); rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("export must not fall back to the last final board: %d %s", rec.Code, rec.Body)
		}
		var kept []int64
		if err := h.pool.QueryRow(ctx, `SELECT array_agg(generation ORDER BY generation) FROM score_snapshots
			WHERE installation_id = 10 AND query_key = 'default'`).Scan(&kept); err != nil || len(kept) != 2 || kept[0] != final || kept[1] != generation {
			t.Fatalf("a provisional board should keep only the last final board and itself: %v %v", kept, err)
		}
	}
	next := final + 3
	h.exec(`UPDATE scoring_state SET generation = $1, input_provisional = false WHERE installation_id = 10`, next)
	job := &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: next}}
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(ctx, job); err != nil {
		t.Fatal(err)
	}
	rec := h.do("POST", "/v1/organizations/acme/scores/query", alice, query, headers)
	if got := decode[defaultBoard](t, rec); rec.Code != http.StatusOK || got.Stale || !got.onlyAlice(2) || !got.endsAt(finalAsOf.Add(2*time.Hour)) {
		t.Fatalf("default query after the final generation = %d %s", rec.Code, rec.Body)
	}
	var defaults int
	if err := h.pool.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = 10 AND query_key = 'default'`).Scan(&defaults); err != nil || defaults != 1 {
		t.Fatalf("a final board should replace every older default board: %d %v", defaults, err)
	}
}

func TestDefaultBoardPeriodDescribesScoredGeneration(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	_, scoredAsOf := scoredState(t, h)
	newer := scoredAsOf.AddDate(0, 0, 2)
	// A publication advances the input watermark before its generation is scored.
	h.exec(`UPDATE scoring_state SET generation = generation + 1, data_as_of = $1 WHERE installation_id = 10`, newer)
	get := func() defaultBoard {
		t.Helper()
		rec := h.do("GET", "/v1/organizations/acme/scores", alice, nil, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("member board = %d %s", rec.Code, rec.Body)
		}
		return decode[defaultBoard](t, rec)
	}
	if got := get(); !got.onlyAlice(2) || !got.endsAt(scoredAsOf) || got.State.DataAsOf == nil || !got.State.DataAsOf.Equal(newer) {
		t.Fatalf("board rows and period must describe the scored generation: %+v", got)
	}
	// A final board stored before boards carried their own watermark takes its public board's.
	h.exec(`UPDATE score_snapshots SET data_as_of = NULL WHERE installation_id = 10 AND query_key = 'default'`)
	if got := get(); !got.onlyAlice(2) || !got.endsAt(scoredAsOf) {
		t.Fatalf("older final board period: %+v", got)
	}
	h.exec(`DELETE FROM score_snapshots WHERE installation_id = 10 AND query_key = 'public'`)
	if got := get(); !got.onlyAlice(2) || got.Period.Start != nil || got.Period.End != nil {
		t.Fatalf("an unknown watermark must not label the board with a newer period: %+v", got)
	}
	// Once nothing newer is published, the state's watermark is the scored one.
	h.exec(`UPDATE scoring_state SET generation = scored_generation, data_as_of = $1 WHERE installation_id = 10`, scoredAsOf)
	if got := get(); !got.onlyAlice(2) || !got.endsAt(scoredAsOf) {
		t.Fatalf("current board without its own watermark: %+v", got)
	}
}
