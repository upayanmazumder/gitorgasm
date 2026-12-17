package scoring_test

import (
	"encoding/json"
	"os"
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
