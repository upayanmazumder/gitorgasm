package integration_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

type processingStage struct {
	State   string     `json:"state"`
	RetryAt *time.Time `json:"retry_at"`
}

type repositoryProgress struct {
	Completed int64 `json:"completed"`
	Total     int64 `json:"total"`
}

type repositoryCheckpoint struct {
	Repository      string     `json:"repository"`
	Phase           string     `json:"phase"`
	EventsCollected int64      `json:"events_collected"`
	CheckpointAt    *time.Time `json:"checkpoint_at"`
}

type processingStatus struct {
	Ingestion          processingStage        `json:"ingestion"`
	Scoring            processingStage        `json:"scoring"`
	Repositories       *repositoryProgress    `json:"repositories"`
	ActiveRepositories []repositoryCheckpoint `json:"active_repositories"`
}

func readProcessing(t *testing.T, h *harness, session string) (processingStatus, scores.ScoringState) {
	t.Helper()
	rec := h.do(http.MethodGet, "/v1/organizations/acme/sync", session, nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync status = %d %s", rec.Code, rec.Body)
	}
	out := decode[struct {
		Processing *processingStatus   `json:"processing"`
		Scoring    scores.ScoringState `json:"scoring"`
	}](t, rec)
	if out.Processing == nil {
		t.Fatal("sync status omitted processing")
	}
	return *out.Processing, out.Scoring
}

func assertStage(t *testing.T, got processingStage, state string, retryAt *time.Time) {
	t.Helper()
	if got.State != state {
		t.Fatalf("processing state = %q; want %q", got.State, state)
	}
	if retryAt == nil {
		if got.RetryAt != nil {
			t.Fatalf("%s retry_at = %v; want null", state, got.RetryAt)
		}
		return
	}
	if got.RetryAt == nil || !got.RetryAt.Equal(*retryAt) || got.RetryAt.Location() != time.UTC {
		t.Fatalf("%s retry_at = %v; want %s in UTC", state, got.RetryAt, retryAt)
	}
}

func TestSyncStatusProcessingFullRun(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "done", "skipped", "waiting", "deleted")
	h.seedTenant(2, "globex", 200, 20, "foreign")
	got, _ := readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "idle", nil)
	assertStage(t, got.Scoring, "idle", nil)
	if got.Repositories != nil {
		t.Fatalf("progress before a full run = %+v", got.Repositories)
	}

	h.exec(`INSERT INTO scoring_state (installation_id, last_failed_at, last_error)
		VALUES (10, now() - interval '1 day', 'private upstream message')`)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts)
		VALUES ('ingest_contributions', '{"installation_id":10,"private":"private job argument"}', 8)`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "queued", nil)
	if got.Repositories != nil {
		t.Fatalf("progress before the job creates a run = %+v", got.Repositories)
	}

	h.exec(`INSERT INTO contribution_runs (installation_id, window_end, input_version)
		VALUES (10, now(), 3)`)
	h.exec(`UPDATE repositories SET deleted_at = now() WHERE github_id = 10003`)
	h.exec(`INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
		SELECT cr.id, v.repository_id, now(), now(), v.phase
		FROM contribution_runs cr CROSS JOIN (VALUES (10000, 'done'), (10001, 'skipped'),
			(10002, 'pulls'), (10003, 'done'), (20000, 'done')) v(repository_id, phase)
		WHERE cr.installation_id = 10`)
	h.exec(`UPDATE river_job SET state='running', attempt=1, attempted_at=now()-interval '49 minutes' WHERE kind='ingest_contributions'`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "running", nil)
	assertStage(t, got.Scoring, "idle", nil)
	if got.Repositories == nil || *got.Repositories != (repositoryProgress{Completed: 2, Total: 3}) {
		t.Fatalf("full-run progress = %+v; want 2/3", got.Repositories)
	}

	h.exec(`UPDATE river_job SET attempted_at=now()-interval '51 minutes' WHERE kind='ingest_contributions'`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "recovering", nil)
	h.exec(`UPDATE river_job SET attempted_at=now()-interval '61 minutes' WHERE kind='ingest_contributions'`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "recovering", nil)

	resumeAt := time.Now().UTC().Add(2 * time.Minute).Truncate(time.Second)
	h.exec(`UPDATE river_job SET state='scheduled', scheduled_at=$1 WHERE kind='ingest_contributions'`, resumeAt)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "queued", &resumeAt)
	h.exec(`UPDATE river_job SET state='available' WHERE kind='ingest_contributions'`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "queued", &resumeAt)
	h.exec(`UPDATE river_job SET state='retryable' WHERE kind='ingest_contributions'`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "retrying", &resumeAt)
	// A webhook job cannot drain dirty work until the open full run resumes.
	h.exec(`INSERT INTO river_job (kind, args, max_attempts, state, attempt, attempted_at)
		VALUES ('ingest_incremental', '{"installation_id":10}', 8, 'running', 1, now())`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "retrying", &resumeAt)
	h.exec(`UPDATE river_job SET scheduled_at=now()-interval '1 minute' WHERE kind='ingest_contributions'`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "retrying", nil)

	h.exec(`UPDATE river_job SET state='discarded', finalized_at=now() WHERE kind='ingest_contributions'`)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts, state)
		VALUES ('ingest_contributions', '{"installation_id":10}', 8, 'pending')`)

	h.exec(`UPDATE scoring_state SET last_failed_at=NULL, last_error=NULL WHERE installation_id=10`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "failed", nil)
	if got.Repositories == nil || *got.Repositories != (repositoryProgress{Completed: 2, Total: 3}) {
		t.Fatalf("stopped full-run progress = %+v; want 2/3", got.Repositories)
	}
	h.exec(`DELETE FROM river_job WHERE kind='ingest_incremental' OR state='pending'`)

	h.exec(`DELETE FROM contribution_run_repositories WHERE repository_id=20000`)
	h.exec(`UPDATE contribution_run_repositories SET phase='done'`)
	client, err := queue.NewInsertClient(h.api)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		var runID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM contribution_runs WHERE installation_id=10`).Scan(&runID); err != nil {
			return err
		}
		generation, err := contributions.PublishContributionRun(ctx, tx, runID, 10)
		if err != nil {
			return err
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: 10, Generation: generation}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, state := readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "complete", nil)
	assertStage(t, got.Scoring, "queued", nil)
	if got.Repositories != nil || state.LastIngestedAt == nil || state.LastScoredAt != nil {
		t.Fatalf("first publication = %+v, progress = %+v", state, got.Repositories)
	}
}

func TestSyncStatusProcessingScoresAndTenantIsolation(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10)
	h.seedTenant(2, "globex", 200, 20)
	ingested := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Second)
	scored := ingested.Add(time.Minute)
	h.exec(`INSERT INTO scoring_state (installation_id, generation, scored_generation, last_ingested_at, last_scored_at, data_as_of, input_version)
		VALUES (10, 3, 2, $1, $2, $1, 3), (20, 3, 0, $1, NULL, $1, 3)`, ingested, scored)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts, state, attempt, attempted_at) VALUES
		('score_organization', '{"installation_id":10,"generation":2}', 8, 'running', 1, now()),
		('score_organization', '{"installation_id":20,"generation":3}', 8, 'running', 1, now()),
		('ingest_contributions', '{"installation_id":20}', 8, 'running', 1, now())`)
	got, state := readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "complete", nil)
	assertStage(t, got.Scoring, "failed", nil)
	if state.LastIngestedAt == nil || !state.LastIngestedAt.Equal(ingested) || state.LastScoredAt == nil || !state.LastScoredAt.Equal(scored) {
		t.Fatalf("outstanding generation changed last-good timestamps: %+v", state)
	}
	if rec := h.do(http.MethodGet, "/v1/organizations/globex/sync", session, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("other tenant status = %d %s", rec.Code, rec.Body)
	}

	h.exec(`INSERT INTO river_job (kind, args, max_attempts) VALUES ('score_organization', '{"installation_id":10,"generation":3}', 8)`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Scoring, "queued", nil)
	current := ` WHERE kind='score_organization' AND args @> '{"installation_id":10,"generation":3}'`
	h.exec(`UPDATE river_job SET state='running', attempt=1, attempted_at=now()-interval '9 minutes'` + current)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Scoring, "running", nil)
	h.exec(`UPDATE river_job SET attempted_at=now()-interval '11 minutes'` + current)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Scoring, "recovering", nil)
	retryAt := time.Now().UTC().Add(2 * time.Minute).Truncate(time.Second)
	h.exec(`UPDATE river_job SET state='retryable', scheduled_at=$1`+current, retryAt)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Scoring, "retrying", &retryAt)

	h.exec(`INSERT INTO score_snapshots (installation_id, generation, query_key, result) VALUES (10, 3, 'default', '{}')`)
	h.exec(`UPDATE scoring_state SET scored_generation=generation, last_scored_at=now() WHERE installation_id=10`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Scoring, "complete", nil)
}

func TestSyncStatusProcessingIncrementalWork(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "source")
	h.exec(`INSERT INTO scoring_state (installation_id, generation, scored_generation, last_ingested_at, last_scored_at)
		VALUES (10, 1, 1, now(), now())`)
	h.exec(`INSERT INTO contribution_dirty_sources (installation_id, repository_id, source_scope, event_time)
		VALUES (10, 10000, 'commits', now())`)
	got, _ := readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "failed", nil)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts, state, attempt, attempted_at)
		VALUES ('ingest_incremental', '{"installation_id":10}', 8, 'running', 1, now()-interval '49 minutes')`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "running", nil)
	h.exec(`UPDATE river_job SET attempted_at=now()-interval '51 minutes' WHERE kind='ingest_incremental'`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "recovering", nil)
	if got.Repositories != nil {
		t.Fatalf("dirty source exposed full-run progress: %+v", got.Repositories)
	}
	h.exec(`DELETE FROM river_job WHERE kind='ingest_incremental'`)
	h.exec(`DELETE FROM contribution_dirty_sources WHERE installation_id=10`)
	h.exec(`INSERT INTO contribution_runs (installation_id, window_end, input_version, source_repository_id, source_scope, dirty_revision)
		VALUES (10, now(), 3, 10000, 'commits', 1)`)
	ctx := t.Context()
	if err := store.WithWorker(ctx, h.worker, 10, func(tx pgx.Tx) error {
		run := &contributions.ContributionRun{InstallationID: 10}
		if err := tx.QueryRow(ctx, `SELECT id, window_end FROM contribution_runs WHERE installation_id = 10`).
			Scan(&run.ID, &run.WindowEnd); err != nil {
			return err
		}
		if _, err := contributions.ClaimRunRepository(ctx, tx, run, 10000); err != nil {
			return err
		}
		return contributions.StageContributionPage(ctx, tx, run.ID, 10000,
			models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseCommits, ItemID: "private-commit"}})
	}); err != nil {
		t.Fatal(err)
	}
	h.exec(`INSERT INTO river_job (kind, args, max_attempts) VALUES ('ingest_contributions', '{"installation_id":10}', 8)`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "failed", nil)
	retryAt := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts, state, scheduled_at)
		VALUES ('ingest_incremental', '{"installation_id":10}', 8, 'retryable', $1)`, retryAt)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "retrying", &retryAt)
	if len(got.ActiveRepositories) != 1 || got.ActiveRepositories[0].Repository != "acme/source" ||
		got.ActiveRepositories[0].Phase != "commits" || got.ActiveRepositories[0].EventsCollected != 0 ||
		got.ActiveRepositories[0].CheckpointAt == nil {
		t.Fatalf("scoped checkpoint = %+v; want acme/source with zero staged events", got.ActiveRepositories)
	}
	h.exec(`DELETE FROM river_job WHERE kind IN ('ingest_contributions', 'ingest_incremental')`)
	h.exec(`UPDATE repositories SET deleted_at=now() WHERE github_id=10000`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "complete", nil)
	if got.ActiveRepositories != nil {
		t.Fatalf("removed repository still exposes checkpoints: %+v", got.ActiveRepositories)
	}
}

func TestSyncStatusRepositoryCheckpoints(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "legacy", "zero", "same-a", "same-b", "older-a", "older-b",
		"older-c", "older-d", "older-e", "done", "skipped", "removed", "claimed", "next", "incompatible", "closed")
	h.seedTenant(2, "globex", 200, 20, "private")
	h.exec(`INSERT INTO contribution_runs (installation_id, window_end, input_version, completed_at) VALUES
		(10, now(), 1, NULL), (10, now(), 3, now()), (10, now(), 3, NULL), (10, now(), 3, NULL), (20, now(), 3, NULL)`)
	h.exec(`INSERT INTO contribution_run_repositories
		(run_id, repository_id, commits_since, activity_since, phase, next_url, item_id, events_collected, checkpoint_at)
		SELECT v.run_id, v.repository_id, now(), now(), v.phase, '/private-cursor', 'private-item', v.events, v.checkpoint
		FROM (VALUES
			(1, 10014, 'issues', 10, '2026-11-02T00:00:00Z'::timestamptz),
			(2, 10015, 'issues', 11, '2026-11-02T00:00:00Z'),
			(3, 10000, 'commits', 5, NULL),
			(3, 10001, 'pulls', 0, '2026-11-01T13:00:00+01:00'),
			(3, 10002, 'issues', 1, '2026-11-01T11:00:00Z'),
			(3, 10003, 'comments', 2, '2026-11-01T11:00:00Z'),
			(3, 10004, 'review_comments', 3, '2026-11-01T10:00:00Z'),
			(3, 10005, 'commits', 4, '2026-11-01T09:00:00Z'),
			(3, 10006, 'commits', 5, '2026-11-01T08:00:00Z'),
			(3, 10007, 'commits', 6, '2026-11-01T07:00:00Z'),
			(3, 10008, 'commits', 7, '2026-11-01T06:00:00Z'),
			(3, 10009, 'done', 8, '2026-11-02T00:00:00Z'),
			(3, 10010, 'skipped', 9, '2026-11-02T00:00:00Z'),
			(3, 10011, 'commits', 10, '2026-11-02T00:00:00Z'),
			(3, 20000, 'commits', 11, '2026-11-02T00:00:00Z'),
			(4, 10013, 'commits', 12, '2026-11-02T00:00:00Z'),
			(5, 20000, 'issues', 13, '2026-11-02T00:00:00Z')
		) v(run_id, repository_id, phase, events, checkpoint)`)
	h.exec(`INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase)
		VALUES (3, 10012, now(), now(), 'commits')`)
	h.exec(`UPDATE repositories SET deleted_at = now() WHERE github_id = 10011`)

	got, _ := readProcessing(t, h, session)
	wantNames := []string{"zero", "same-a", "same-b", "older-a", "older-b", "older-c", "older-d", "older-e"}
	wantPhases := []string{"pulls", "issues", "comments", "review_comments", "commits", "commits", "commits", "commits"}
	if len(got.ActiveRepositories) != len(wantNames) {
		t.Fatalf("active repositories = %+v; want eight", got.ActiveRepositories)
	}
	for i, checkpoint := range got.ActiveRepositories {
		if checkpoint.Repository != "acme/"+wantNames[i] || checkpoint.Phase != wantPhases[i] ||
			checkpoint.EventsCollected != int64(i) || checkpoint.CheckpointAt == nil || checkpoint.CheckpointAt.Location() != time.UTC {
			t.Fatalf("active repository %d = %+v", i, checkpoint)
		}
	}
	first := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	if !got.ActiveRepositories[0].CheckpointAt.Equal(first) {
		t.Fatalf("checkpoint time = %s; want %s", got.ActiveRepositories[0].CheckpointAt, first)
	}
	if rec := h.do(http.MethodGet, "/v1/organizations/globex/sync", session, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("foreign checkpoints = %d %s", rec.Code, rec.Body)
	}

	h.exec(`UPDATE contribution_run_repositories SET phase = 'done' WHERE run_id = 3 AND repository_id BETWEEN 10001 AND 10008`)
	got, _ = readProcessing(t, h, session)
	if len(got.ActiveRepositories) != 1 || got.ActiveRepositories[0] != (repositoryCheckpoint{
		Repository: "acme/legacy", Phase: "commits", EventsCollected: 5,
	}) {
		t.Fatalf("legacy checkpoint = %+v", got.ActiveRepositories)
	}
	h.exec(`UPDATE contribution_runs SET completed_at = now() WHERE id = 3`)
	got, _ = readProcessing(t, h, session)
	if len(got.ActiveRepositories) != 1 || got.ActiveRepositories[0].Repository != "acme/next" {
		t.Fatalf("next run checkpoints = %+v", got.ActiveRepositories)
	}
	h.exec(`UPDATE contribution_runs SET completed_at = now() WHERE id = 4`)
	got, _ = readProcessing(t, h, session)
	if got.ActiveRepositories != nil {
		t.Fatalf("no compatible open run: active repositories = %+v", got.ActiveRepositories)
	}
}

// Status ownership follows the run the worker would resume, so stale runs never hide a queued full job.
func TestSyncStatusIgnoresRunsTheWorkerWouldNotResume(t *testing.T) {
	h := newHarness(t)
	session := h.seedTenant(1, "acme", 100, 10, "source", "other")
	h.exec(`INSERT INTO scoring_state (installation_id, generation, scored_generation, last_ingested_at, last_scored_at)
		VALUES (10, 1, 1, now(), now())`)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts) VALUES ('ingest_contributions', '{"installation_id":10}', 8)`)
	pending := func() string {
		t.Helper()
		var kind string
		if err := store.WithWorker(t.Context(), h.worker, 10, func(tx pgx.Tx) error {
			var err error
			kind, err = contributions.PendingRunKind(t.Context(), tx, 10, time.Now())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return kind
	}
	assertQueued := func(label, wantPending string) {
		t.Helper()
		if got := pending(); got != wantPending {
			t.Fatalf("%s: worker pending run = %q; want %q", label, got, wantPending)
		}
		got, _ := readProcessing(t, h, session)
		assertStage(t, got.Ingestion, "queued", nil)
		if got.ActiveRepositories != nil {
			t.Fatalf("%s: stale checkpoint reported as active: %+v", label, got.ActiveRepositories)
		}
		if got.Repositories != nil {
			t.Fatalf("%s: stale full-run progress = %+v", label, got.Repositories)
		}
	}

	// An expired scoped run ahead of the queued full job.
	h.exec(`INSERT INTO contribution_runs (installation_id, window_end, input_version, source_repository_id, source_scope, dirty_revision, started_at)
		VALUES (10, now(), 3, 10000, 'commits', 1, now() - interval '8 days')`)
	h.exec(`INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase, events_collected, checkpoint_at)
		SELECT id, 10000, now(), now(), 'commits', 4, now() FROM contribution_runs WHERE installation_id = 10`)
	assertQueued("expired scoped run", "")

	// A fresh scoped run whose repository was removed.
	h.exec(`UPDATE contribution_runs SET started_at = now() WHERE installation_id = 10`)
	h.exec(`UPDATE repositories SET deleted_at = now() WHERE github_id = 10000`)
	assertQueued("tombstoned scoped run", "")

	// An expired full run keeps no progress the worker would discard.
	h.exec(`DELETE FROM contribution_runs WHERE installation_id = 10`)
	h.exec(`INSERT INTO contribution_runs (installation_id, window_end, input_version, started_at)
		VALUES (10, now(), 3, now() - interval '8 days')`)
	h.exec(`INSERT INTO contribution_run_repositories (run_id, repository_id, commits_since, activity_since, phase, events_collected, checkpoint_at)
		SELECT id, 10001, now(), now(), 'commits', 2, now() FROM contribution_runs WHERE installation_id = 10`)
	assertQueued("expired full run", "")

	// The worker resumes a fresh scoped run on a live repository, so it still owns the status.
	h.exec(`DELETE FROM contribution_runs WHERE installation_id = 10`)
	h.exec(`INSERT INTO contribution_runs (installation_id, window_end, input_version, source_repository_id, source_scope, dirty_revision)
		VALUES (10, now(), 3, 10001, 'commits', 1)`)
	if got := pending(); got != "scoped" {
		t.Fatalf("worker pending run = %q; want scoped", got)
	}
	got, _ := readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "failed", nil)
}
