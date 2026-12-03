package integration_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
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

type processingStatus struct {
	Ingestion    processingStage     `json:"ingestion"`
	Scoring      processingStage     `json:"scoring"`
	Repositories *repositoryProgress `json:"repositories"`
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
		VALUES (10, now(), 2)`)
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
		VALUES (10, 3, 2, $1, $2, $1, 2), (20, 3, 0, $1, NULL, $1, 2)`, ingested, scored)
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
		VALUES (10, now(), 2, 10000, 'commits', 1)`)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts) VALUES ('ingest_contributions', '{"installation_id":10}', 8)`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "failed", nil)
	retryAt := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	h.exec(`INSERT INTO river_job (kind, args, max_attempts, state, scheduled_at)
		VALUES ('ingest_incremental', '{"installation_id":10}', 8, 'retryable', $1)`, retryAt)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "retrying", &retryAt)
	h.exec(`DELETE FROM river_job WHERE kind IN ('ingest_contributions', 'ingest_incremental')`)
	h.exec(`UPDATE repositories SET deleted_at=now() WHERE github_id=10000`)
	got, _ = readProcessing(t, h, session)
	assertStage(t, got.Ingestion, "complete", nil)
}
