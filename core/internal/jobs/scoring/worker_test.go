package scoring_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func TestDefaultSnapshotLast30Days(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	asOf := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, data_as_of, input_version)
		VALUES (11, 1, $1, $2)`, asOf, contributions.InputVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO contribution_events
		(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, 'old', 500, 'actor', 'commit', $1, false, 'commits'),
		       (11, 101, 'new', 500, 'actor', 'commit', $2, false, 'commits')`,
		asOf.AddDate(0, 0, -40), asOf.AddDate(0, 0, -5)); err != nil {
		t.Fatal(err)
	}
	w := scoring.Worker{Pool: worker, Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)}
	if err := w.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: 1}}); err != nil {
		t.Fatal(err)
	}
	var result json.RawMessage
	if err := owner.QueryRow(ctx, `SELECT result FROM score_snapshots
		WHERE installation_id=11 AND generation=1 AND query_key='default'`).Scan(&result); err != nil {
		t.Fatal(err)
	}
	var board struct {
		Contributors []struct {
			Counts struct {
				Commits uint32 `json:"commits"`
			} `json:"counts"`
		} `json:"contributors"`
	}
	if err := json.Unmarshal(result, &board); err != nil {
		t.Fatal(err)
	}
	if len(board.Contributors) != 1 || board.Contributors[0].Counts.Commits != 1 {
		t.Fatalf("default snapshot is not the last 30 days: %s", result)
	}
}

func TestPublicSnapshotExcludesPrivateRepositories(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	asOf := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if _, err := owner.Exec(ctx, `UPDATE repositories SET private = true WHERE github_id = 102`); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, data_as_of, input_version) VALUES (11, 1, $1, $2)`,
		asOf, contributions.InputVersion); err != nil {
		t.Fatal(err)
	}
	at := asOf.AddDate(0, 0, -5)
	if _, err := owner.Exec(ctx, `INSERT INTO contribution_events
		(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, 'pub', 500, 'actor', 'commit', $1, false, 'commits'),
		       (11, 102, 'priv-a', 500, 'actor', 'commit', $1, false, 'commits'),
		       (11, 102, 'priv-b', 600, 'secret', 'commit', $1, false, 'commits')`, at); err != nil {
		t.Fatal(err)
	}
	w := scoring.Worker{Pool: worker, Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)}
	if err := w.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: 1}}); err != nil {
		t.Fatal(err)
	}
	load := func(key string) json.RawMessage {
		t.Helper()
		var result json.RawMessage
		if err := owner.QueryRow(ctx, `SELECT result FROM score_snapshots
			WHERE installation_id=11 AND generation=1 AND query_key=$1`, key).Scan(&result); err != nil {
			t.Fatalf("%s snapshot: %v", key, err)
		}
		return result
	}
	type board struct {
		Contributors []struct {
			UserLogin string `json:"userLogin"`
			Counts    struct {
				Commits uint32 `json:"commits"`
			} `json:"counts"`
		} `json:"contributors"`
		Repositories []struct {
			RepoName string `json:"repoName"`
		} `json:"repositories"`
		Teams []json.RawMessage `json:"teams"`
	}
	var public, full board
	if err := json.Unmarshal(load("public"), &public); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(load("default"), &full); err != nil {
		t.Fatal(err)
	}
	if len(public.Repositories) != 1 || public.Repositories[0].RepoName != "acme/first" {
		t.Fatalf("public repositories = %+v", public.Repositories)
	}
	if len(public.Contributors) != 1 || public.Contributors[0].UserLogin != "actor" || public.Contributors[0].Counts.Commits != 1 {
		t.Fatalf("public contributors = %+v", public.Contributors)
	}
	if public.Teams == nil || len(public.Teams) != 0 {
		t.Fatalf("public teams = %v, want empty array", public.Teams)
	}
	if len(full.Contributors) != 2 {
		t.Fatalf("default snapshot lost private activity: %+v", full.Contributors)
	}
}

func TestScoresNotificationOnlyWhenBoardsChange(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	asOf := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, data_as_of, input_version)
		VALUES (11, 1, $1, $2)`, asOf, contributions.InputVersion); err != nil {
		t.Fatal(err)
	}
	addCommit := func(id string) {
		t.Helper()
		if _, err := owner.Exec(ctx, `INSERT INTO contribution_events
			(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
			VALUES (11, 101, $1, 500, 'actor', 'commit', $2, false, 'commits')`, id, asOf.AddDate(0, 0, -2)); err != nil {
			t.Fatal(err)
		}
	}
	w := scoring.Worker{Pool: worker, Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)}
	score := func(generation int64) int {
		t.Helper()
		if _, err := owner.Exec(ctx, `UPDATE scoring_state SET generation = $1 WHERE installation_id = 11`, generation); err != nil {
			t.Fatal(err)
		}
		if err := w.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: generation}}); err != nil {
			t.Fatal(err)
		}
		var queued int
		if err := owner.QueryRow(ctx, `SELECT count(*) FROM river_job
			WHERE kind = 'notify_installation' AND args->>'category' = 'org_scores_ready'`).Scan(&queued); err != nil {
			t.Fatal(err)
		}
		return queued
	}
	addCommit("a")
	if got := score(1); got != 1 {
		t.Fatalf("first scores queued %d notifications, want 1", got)
	}
	if got := score(2); got != 1 {
		t.Fatalf("a generation with the same boards queued a notification: %d, want 1", got)
	}
	addCommit("b")
	if got := score(3); got != 2 {
		t.Fatalf("changed boards queued %d notifications in total, want 2", got)
	}
	// A provisional board replaces the older final one during a sync; members see it now.
	if _, err := owner.Exec(ctx, `UPDATE score_snapshots SET generation = 4, provisional = true, data_as_of = $1
		WHERE installation_id = 11 AND query_key = 'default'`, asOf); err != nil {
		t.Fatal(err)
	}
	if got := score(4); got != 2 {
		t.Fatalf("final scores matching the provisional board queued %d notifications in total, want 2", got)
	}
}

func TestOversizedDatabaseInputCancelsScoringJobs(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	asOf := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	bucket := queue.ProvisionalScoreBucketEnd(asOf)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state
		(installation_id, generation, data_as_of, input_version, input_provisional, provisional_bucket)
		VALUES (11, 1, $1, $2, true, $3)`, asOf, contributions.InputVersion, bucket); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO contribution_events
		(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, metadata, source_scope)
		SELECT 11, 101, i::text, 500, 'actor', 'commit', $1, false, jsonb_build_object('extra', repeat('x', 1 << 20)), 'commits'
		FROM generate_series(1, 25) AS i`, asOf.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	plan, err := scorer.WorkerPlan(320<<20, 64<<20)
	if err != nil {
		t.Fatal(err)
	}
	runner := scorer.NewPlanned(os.Getenv("SCORING_BIN"), plan, time.Second)
	requireCancelled := func(err error) {
		t.Helper()
		if _, ok := errors.AsType[*river.JobCancelError](err); !ok || !strings.Contains(err.Error(), fmt.Sprintf("input exceeds %d bytes", plan.InputBytes)) {
			t.Fatalf("oversized scoring job = %v, want cancellation with the size limit", err)
		}
	}
	provisional := scoring.ProvisionalWorker{Pool: worker, Scorer: runner}
	requireCancelled(provisional.Work(ctx, &river.Job[queue.ScoreProvisional]{Args: queue.ScoreProvisional{InstallationID: installationID, Bucket: bucket}}))
	if _, err := owner.Exec(ctx, `UPDATE scoring_state SET input_provisional = false WHERE installation_id = 11`); err != nil {
		t.Fatal(err)
	}
	final := scoring.Worker{Pool: worker, Scorer: runner}
	requireCancelled(final.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: 1}}))
}

func TestOversizedOutputCancelsScoringJobs(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	asOf := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	bucket := queue.ProvisionalScoreBucketEnd(asOf)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state
		(installation_id, generation, data_as_of, input_version, input_provisional, provisional_bucket)
		VALUES (11, 1, $1, $2, true, $3)`, asOf, contributions.InputVersion, bucket); err != nil {
		t.Fatal(err)
	}
	// Each event has its own contributor, so the boards are larger than their input.
	if _, err := owner.Exec(ctx, `INSERT INTO contribution_events
		(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		SELECT 11, 101, i::text, 1000 + i, 'actor' || i, 'commit', $1, false, 'commits'
		FROM generate_series(1, 20) AS i`, asOf.AddDate(0, 0, -1)); err != nil {
		t.Fatal(err)
	}
	runner := scorer.NewPlanned(os.Getenv("SCORING_BIN"), scorer.MemoryPlan{Slots: 1, InputBytes: 1 << 20, OutputBytes: 1 << 10}, time.Second)
	requireCancelled := func(err error) {
		t.Helper()
		if _, ok := errors.AsType[*river.JobCancelError](err); !ok || !strings.Contains(err.Error(), "output exceeds 1024 bytes") {
			t.Fatalf("scoring job with an oversized result = %v, want cancellation with the output limit", err)
		}
	}
	provisional := scoring.ProvisionalWorker{Pool: worker, Scorer: runner}
	requireCancelled(provisional.Work(ctx, &river.Job[queue.ScoreProvisional]{Args: queue.ScoreProvisional{InstallationID: installationID, Bucket: bucket}}))
	if _, err := owner.Exec(ctx, `UPDATE scoring_state SET input_provisional = false WHERE installation_id = 11`); err != nil {
		t.Fatal(err)
	}
	final := scoring.Worker{Pool: worker, Scorer: runner}
	requireCancelled(final.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: 1}}))
}

func TestUnscorableActiveRulesCancelScoringJobs(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	asOf := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	bucket := queue.ProvisionalScoreBucketEnd(time.Now()).Add(-time.Hour)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, data_as_of, input_version, input_provisional, provisional_bucket)
		VALUES (11, 1, $1, $2, true, $3)`, asOf, contributions.InputVersion, bucket); err != nil {
		t.Fatal(err)
	}
	// Rules stored before the size limit existed are still active.
	huge := `{"rules":{"basePoints":[{"type":"commit","points":1e308}],"multipliers":[],"reviewStateWeights":[],"dailyQuotas":[],` +
		`"diminishingReturns":{"weeklyThreshold":100,"decayFactor":0,"floorFraction":1},"zeroPointConditions":[],"spamPenalty":0,"prClosedNoMergePenalty":0}}`
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_presets (installation_id, name, query, is_active) VALUES (11, 'private-name', $1::jsonb, true)`, huge); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO contribution_events
		(installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot, source_scope)
		VALUES (11, 101, 'c', 500, 'actor', 'commit', $1, false, 'commits')`, asOf.AddDate(0, 0, -5)); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, nil))
	runner := scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)
	requireCancelled := func(name string, err error) {
		t.Helper()
		if _, ok := errors.AsType[*river.JobCancelError](err); !ok {
			t.Fatalf("%s job = %v, want a cancelled job", name, err)
		}
		if strings.Contains(err.Error(), "private-name") || strings.Contains(err.Error(), "1e308") {
			t.Fatalf("%s job error carries rule details: %v", name, err)
		}
	}
	provisional := scoring.ProvisionalWorker{Pool: worker, Scorer: runner, Log: log}
	requireCancelled("provisional", provisional.Work(ctx, &river.Job[queue.ScoreProvisional]{Args: queue.ScoreProvisional{InstallationID: installationID, Bucket: bucket}}))
	if _, err := owner.Exec(ctx, `UPDATE scoring_state SET input_provisional = false WHERE installation_id = 11`); err != nil {
		t.Fatal(err)
	}
	final := scoring.Worker{Pool: worker, Scorer: runner, Log: log}
	requireCancelled("final", final.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: 1}}))
	if n := strings.Count(logs.String(), "the active scoring rules cannot be scored"); n != 2 || !strings.Contains(logs.String(), "installation_id=11") ||
		strings.Contains(logs.String(), "private-name") {
		t.Fatalf("logs = %q", logs.String())
	}
	var snapshots int
	if err := owner.QueryRow(ctx, `SELECT count(*) FROM score_snapshots WHERE installation_id = 11`).Scan(&snapshots); err != nil || snapshots != 0 {
		t.Fatalf("snapshots = %d, %v", snapshots, err)
	}
}
