package integration_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

type scoredRows struct {
	Stale bool `json:"stale"`
	Data  []struct {
		UserID int64   `json:"userId"`
		Score  float64 `json:"score"`
	} `json:"data"`
}

// publishUnscored republishes one repository of installation 10 without running the scorer.
func publishUnscored(t *testing.T, h *harness, coverage time.Time, events ...models.Contribution) int64 {
	t.Helper()
	ctx := t.Context()
	run, err := contributions.BeginContributionRun(ctx, h.pool, 10, coverage)
	if err != nil {
		t.Fatal(err)
	}
	repository := events[0].RepositoryID
	if _, err := contributions.ClaimRunRepository(ctx, h.pool, run, repository); err != nil {
		t.Fatal(err)
	}
	for i := range events {
		events[i].EventID = fmt.Sprintf("%d-unscored-%d", run.ID, i)
	}
	var generation int64
	if err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		page := models.ContributionPage{Events: events, Next: models.ContributionCursor{Phase: models.PhaseDone}}
		if err := contributions.StageContributionPage(ctx, tx, run.ID, repository, page); err != nil {
			return err
		}
		var publishErr error
		generation, publishErr = contributions.PublishContributionRun(ctx, tx, run.ID, 10)
		return publishErr
	}); err != nil {
		t.Fatal(err)
	}
	return generation
}

func scoreGeneration(t *testing.T, h *harness, generation int64) {
	t.Helper()
	job := &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: 10, Generation: generation}}
	if err := (&scoring.Worker{Pool: h.worker, Scorer: testScorer()}).Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
}

func TestRelativeAndAnchoredQueriesEachKeepTheirLastResult(t *testing.T) {
	for _, order := range []string{"relative first", "anchored first"} {
		t.Run(order, func(t *testing.T) {
			h, alice, _, _, _ := newScoreFixture(t)
			headers := map[string]string{"Origin": appOrigin}
			var asOf time.Time
			if err := h.pool.QueryRow(t.Context(), `SELECT data_as_of FROM scoring_state WHERE installation_id=10`).Scan(&asOf); err != nil {
				t.Fatal(err)
			}
			relative := `{"period":{"kind":"preset","preset":"last7_days"}}`
			anchored := fmt.Sprintf(`{"period":{"kind":"preset","preset":"last7_days","as_of":%q}}`, asOf.UTC().Format(time.RFC3339Nano))
			queries := []string{relative, anchored}
			if order == "anchored first" {
				queries = []string{anchored, relative}
			}
			const path = "/v1/organizations/acme/scores/query"
			check := func(rec *httptest.ResponseRecorder, query string, stale bool, want ...float64) {
				t.Helper()
				got := decode[scoredRows](t, rec)
				if rec.Code != http.StatusOK || got.Stale != stale || len(got.Data) != len(want) {
					t.Fatalf("%s = %d %s, want stale=%v %v", query, rec.Code, rec.Body, stale, want)
				}
				for i, score := range want {
					if got.Data[i].Score != score {
						t.Fatalf("%s = %s, want %v", query, rec.Body, want)
					}
				}
			}
			ask := func(query string, stale bool, want ...float64) {
				t.Helper()
				check(h.do("POST", path, alice, []byte(query), headers), query, stale, want...)
			}
			for _, query := range queries {
				ask(query, false, 2)
			}
			h.exec(`UPDATE scoring_state SET generation=generation+1 WHERE installation_id=10`)
			for _, query := range queries {
				ask(query, true, 2)
			}
			// The server also accepts explicit null as the omitted anchor, outside the schema.
			nullAnchor := `{"period":{"kind":"preset","preset":"last7_days","as_of":null}}`
			check(h.doInvalid("POST", path, alice, []byte(nullAnchor), headers), nullAnchor, true, 2)
			// Eight days later with no new events, only the anchored request still covers them.
			var generation int64
			if err := h.pool.QueryRow(t.Context(), `UPDATE scoring_state SET generation=generation+1, data_as_of=data_as_of+interval '8 days'
				WHERE installation_id=10 RETURNING generation`).Scan(&generation); err != nil {
				t.Fatal(err)
			}
			scoreGeneration(t, h, generation)
			ask(relative, false)
			ask(anchored, false, 2)
		})
	}
}

func TestPublicOverviewDescribesTheSamePublicationAsItsBoard(t *testing.T) {
	h, _, _, start, publish := newScoreFixture(t)
	h.exec(`UPDATE repositories SET private=false, visibility='public' WHERE github_id=10000`)
	publish(10, 10000, 7, "alice", start.Add(2*time.Hour))
	read := func() (publicOverview, float64) {
		t.Helper()
		rec := h.do("GET", "/v1/public/organizations/acme/overview", "", nil, nil)
		overview := decode[publicOverview](t, rec)
		if rec.Code != http.StatusOK || len(overview.TopContributors) != 1 {
			t.Fatalf("overview = %d %s", rec.Code, rec.Body)
		}
		rec = h.do("GET", "/v1/public/organizations/acme/scores", "", nil, nil)
		board := decode[scoredRows](t, rec)
		if rec.Code != http.StatusOK || len(board.Data) != 1 {
			t.Fatalf("scores = %d %s", rec.Code, rec.Body)
		}
		return overview, board.Data[0].Score
	}
	overview, score := read()
	if score != 1 || overview.Counts["commit"] != 1 || overview.Counts["issue_open"] != 0 || overview.TopContributors[0].EventCount != 1 {
		t.Fatalf("first publication: score %v, overview %+v", score, overview)
	}
	// A historical issue inside the window is published, but the scorer has not run yet.
	generation := publishUnscored(t, h, start.Add(4*time.Hour),
		models.Contribution{RepositoryID: 10000, UserID: 7, Login: "alice", Kind: "commit", OccurredAt: start.Add(2 * time.Hour), SourceScope: "commits"},
		models.Contribution{RepositoryID: 10000, UserID: 7, Login: "alice", Kind: "issue_open", OccurredAt: start.Add(-24 * time.Hour), SourceScope: "issue:5"})
	overview, score = read()
	if score != 1 || overview.Counts["issue_open"] != 0 || overview.ActiveContributors != 1 || overview.TopContributors[0].EventCount != 1 {
		t.Fatalf("overview must wait for its board: score %v, overview %+v", score, overview)
	}
	scoreGeneration(t, h, generation)
	overview, score = read()
	if score != 3 || overview.Counts["commit"] != 1 || overview.Counts["issue_open"] != 1 || overview.TopContributors[0].EventCount != 2 {
		t.Fatalf("after scoring: score %v, overview %+v", score, overview)
	}
}

func TestActivationRejectsRulesThatCannotScoreFinitely(t *testing.T) {
	h, alice, _, _, _ := newScoreFixture(t)
	headers := map[string]string{"Origin": appOrigin}
	if rec := h.do("GET", "/v1/organizations/acme/scores/presets", alice, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("presets = %d %s", rec.Code, rec.Body)
	}
	requirePresetScore(t, h, alice, "", 2)
	huge := `{"rules":{"basePoints":[{"type":"commit","points":1e308}],"multipliers":[],"reviewStateWeights":[],"dailyQuotas":[],` +
		`"diminishingReturns":{"weeklyThreshold":100,"decayFactor":0,"floorFraction":1},"zeroPointConditions":[],"spamPenalty":0,"prClosedNoMergePenalty":0}}`
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/huge", alice, []byte(huge), headers); rec.Code != http.StatusBadRequest || decode[adminError](t, rec).Error.Code != "invalid_query" {
		t.Fatalf("save = %d %s", rec.Code, rec.Body)
	}
	// A preset stored before this limit existed must not become active either.
	h.exec(`INSERT INTO scoring_presets(installation_id, name, query) VALUES (10, 'huge', $1::jsonb)`, huge)
	generation, jobs := presetGeneration(t, h)
	if rec := h.do("PUT", "/v1/organizations/acme/scores/presets/huge/active", alice, nil, headers); rec.Code != http.StatusBadRequest || decode[adminError](t, rec).Error.Code != "invalid_query" {
		t.Fatalf("activate = %d %s", rec.Code, rec.Body)
	}
	if next, nextJobs := presetGeneration(t, h); next != generation || nextJobs != jobs {
		t.Fatalf("rejected activation changed generation/jobs: %d/%d -> %d/%d", generation, jobs, next, nextJobs)
	}
	var active string
	if err := h.pool.QueryRow(t.Context(), `SELECT name FROM scoring_presets WHERE installation_id=10 AND is_active`).Scan(&active); err != nil || active != "Default" {
		t.Fatalf("active preset = %q, %v", active, err)
	}
	// The next publication still scores with the previous rules.
	var next int64
	if err := h.pool.QueryRow(t.Context(), `UPDATE scoring_state SET generation=generation+1 WHERE installation_id=10 RETURNING generation`).Scan(&next); err != nil {
		t.Fatal(err)
	}
	scoreGeneration(t, h, next)
	requirePresetScore(t, h, alice, "", 2)
}
