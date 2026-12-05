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
