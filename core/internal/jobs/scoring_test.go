package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

func eventCount(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM contribution_events WHERE installation_id = $1`, instID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assertTransientIngestionFailure(t *testing.T, pool *pgxpool.Pool, err error) {
	t.Helper()
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != github.KindTransient || apiErr.Status != http.StatusBadGateway || apiErr.Message != privateContributionError {
		t.Fatalf("worker error = %v, want transient GitHub 502", err)
	}
	var code string
	if err := pool.QueryRow(t.Context(), `SELECT last_error FROM scoring_state WHERE installation_id = $1`, instID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if code != "github_unavailable" {
		t.Errorf("stored failure = %q, want github_unavailable without upstream text", code)
	}
}

func scoringState(t *testing.T, pool *pgxpool.Pool) scores.ScoringState {
	t.Helper()
	ctx := context.Background()
	var state scores.ScoringState
	err := store.WithWorker(ctx, testdb.Worker(t, pool), instID, func(tx pgx.Tx) error {
		var err error
		state, err = scores.WorkerScoringState(ctx, tx, instID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func scoringSnapshot(ctx context.Context, pool *pgxpool.Pool, generation int64) (json.RawMessage, error) {
	var result json.RawMessage
	err := pool.QueryRow(ctx, `SELECT result FROM score_snapshots WHERE installation_id = $1 AND generation = $2 AND query_key = 'default'`, instID, generation).Scan(&result)
	return result, err
}

func TestIngestionSkipsGoneRepositoriesResumesAndPublishesOnlyCompleteRuns(t *testing.T) {
	f := &fakeGitHub{contributions: true}
	pool, gh := setup(t, f)
	worker := testdb.Worker(t, pool)
	ctx := context.Background()
	seedStale(t, pool)
	if err := work(t, &sync.Worker{Pool: worker, GitHub: gh, Now: time.Now, Revocations: webhooks.NewSystem(testdb.System(t, pool))}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	ingester := &ingest.Worker{Pool: worker, GitHub: gh, Now: func() time.Time { return at }}
	job := &river.Job[queue.IngestContributions]{Args: queue.IngestContributions{InstallationID: instID}}
	score := &scoring.Worker{Pool: worker, Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)}

	// A repository GitHub no longer serves is skipped instead of blocking the organization.
	f.setRepoStatus("web", http.StatusNotFound)
	if err := ingester.Work(ctx, job); err != nil {
		t.Fatalf("initial ingestion: %v", err)
	}
	if state := scoringState(t, pool); state.Generation != 1 || !state.IngestionFailed || eventCount(t, pool) != 2 {
		t.Fatalf("after skip: state=%+v events=%d", state, eventCount(t, pool))
	}
	if err := score.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: instID, Generation: 1}}); err != nil {
		t.Fatalf("score: %v", err)
	}
	original, err := scoringSnapshot(ctx, pool, 1)
	if err != nil || original == nil {
		t.Fatalf("stored scores = %s, %v", original, err)
	}
	var data struct {
		Contributors []json.RawMessage `json:"contributors"`
	}
	if err := json.Unmarshal(original, &data); err != nil || len(data.Contributors) != 1 {
		t.Fatalf("contributors = %s, %v", original, err)
	}

	// Incomplete version-2 coverage must retry history even on the same day.
	if err := ingester.Work(ctx, job); err != nil || scoringState(t, pool).Generation != 2 || scoringState(t, pool).InputVersion != 0 {
		t.Fatalf("same-day historical retry: %v", err)
	}

	// Next day: "web" is back, "infra" hits a rate limit. The run snoozes, keeps finished
	// repositories, and does not clear the previous incomplete-coverage failure.
	ingester.Now = func() time.Time { return at.Add(25 * time.Hour) }
	f.setRepoStatus("web", 0)
	f.setRepoStatus("infra", http.StatusForbidden)
	apiCalls := f.calls("api")
	err = ingester.Work(ctx, job)
	var snooze *river.JobSnoozeError
	if !errors.As(err, &snooze) {
		t.Fatalf("rate limit: err = %v, want snooze", err)
	}
	if state := scoringState(t, pool); state.Generation != 2 || !state.IngestionFailed {
		t.Fatalf("after rate limit: %+v", state)
	}

	// A server error is recorded; published scores stay unchanged.
	f.setRepoStatus("infra", http.StatusBadGateway)
	assertTransientIngestionFailure(t, pool, ingester.Work(ctx, job))
	if state := scoringState(t, pool); state.Generation != 2 || !state.IngestionFailed {
		t.Fatalf("after failure: %+v", state)
	}
	if unchanged, _ := scoringSnapshot(ctx, pool, 1); string(unchanged) != string(original) {
		t.Fatal("failed ingestion changed scores")
	}

	// The retry resumes: "api" finished in the first attempt and is not fetched again.
	f.setRepoStatus("infra", 0)
	if err := ingester.Work(ctx, job); err != nil {
		t.Fatalf("resumed ingestion: %v", err)
	}
	if got := f.calls("api") - apiCalls; got != 1 {
		t.Fatalf("api fetched %d times across resumed attempts, want 1", got)
	}
	state := scoringState(t, pool)
	if state.Generation != 3 || state.IngestionFailed || state.InputVersion != 2 {
		t.Fatalf("after resume: %+v", state)
	}
	// "web" was skipped yesterday, so it has no watermark and is claimed fresh in this run.
	if n := eventCount(t, pool); n != 3 {
		t.Fatalf("events = %d, want 3 (idempotent per repository)", n)
	}
	if err := score.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: instID, Generation: 3}}); err != nil {
		t.Fatalf("second score: %v", err)
	}
	if state := scoringState(t, pool); state.ScoredGeneration != 3 {
		t.Fatalf("scored generation = %d", state.ScoredGeneration)
	}
}
