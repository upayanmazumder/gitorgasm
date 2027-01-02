package scoring_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/ingest"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/scoring"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const installationID = 11

func newProvisionalFixture(t *testing.T) (*pgxpool.Pool, *pgxpool.Pool) {
	t.Helper()
	owner := testdb.New(t)
	if _, err := owner.Exec(t.Context(), `INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (101, 11, 1, 'first', 'acme/first', false, false, false, now()),
		       (102, 11, 1, 'second', 'acme/second', false, false, false, now());
		INSERT INTO users (github_id, login) VALUES (9, 'owner');
		INSERT INTO user_installations (user_id, installation_id) SELECT id, 11 FROM users WHERE github_id=9;`); err != nil {
		t.Fatal(err)
	}
	return owner, testdb.Worker(t, owner)
}

func TestProvisionalScoringCoalescesAndMatchesFinalData(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	client, err := queue.NewInsertClient(worker)
	if err != nil {
		t.Fatal(err)
	}
	when := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	var run *contributions.ContributionRun
	write := func(fn func(pgx.Tx) error) {
		t.Helper()
		if err := store.WithWorker(ctx, worker, installationID, fn); err != nil {
			t.Fatal(err)
		}
	}
	write(func(tx pgx.Tx) error {
		var err error
		run, err = contributions.BeginContributionRun(ctx, tx, installationID, when)
		return err
	})
	for _, id := range []int64{101, 102} {
		write(func(tx pgx.Tx) error {
			if _, err := contributions.ClaimRunRepository(ctx, tx, run, id); err != nil {
				return err
			}
			return contributions.StageContributionPage(ctx, tx, run.ID, id, models.ContributionPage{
				Events: []models.Contribution{{RepositoryID: id, EventID: "commit", UserID: id + 1000,
					Login: "actor", Kind: "commit", SourceScope: "commits", OccurredAt: when.Add(-time.Hour)}},
				Next: models.ContributionCursor{Phase: models.PhaseDone},
			})
		})
		write(func(tx pgx.Tx) error {
			published, err := ingest.PublishReady(ctx, tx, client, run.ID, installationID, func() time.Time { return when })
			if err == nil && published != 1 {
				return errors.New("checkpoint did not publish exactly one new repository")
			}
			return err
		})
	}
	var jobs int
	var bucket time.Time
	if err := owner.QueryRow(ctx, `SELECT count(*), min(scheduled_at) FROM river_job
		WHERE kind=$1 AND args->>'installation_id'='11'`, queue.ScoreProvisional{}.Kind()).Scan(&jobs, &bucket); err != nil {
		t.Fatal(err)
	}
	if jobs != 1 || !bucket.Equal(queue.ProvisionalScoreBucketEnd(when)) {
		t.Fatalf("expected one scheduled score for two batches: jobs=%d bucket=%s", jobs, bucket)
	}
	runner := scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)
	provisionalWorker := scoring.ProvisionalWorker{Pool: worker, Scorer: runner}
	if err := provisionalWorker.Work(ctx, &river.Job[queue.ScoreProvisional]{Args: queue.ScoreProvisional{InstallationID: installationID, Bucket: bucket}}); err != nil {
		t.Fatal(err)
	}
	var partialGeneration int64
	var asOf time.Time
	if err := owner.QueryRow(ctx, `SELECT state.generation, snapshot.data_as_of FROM scoring_state state
		JOIN score_snapshots snapshot ON snapshot.installation_id=state.installation_id AND snapshot.generation=state.scored_generation
		WHERE state.installation_id=11 AND state.generation=state.scored_generation AND snapshot.provisional`).Scan(&partialGeneration, &asOf); err != nil || !asOf.Equal(when) {
		t.Fatalf("bucket did not score latest coherent input: generation=%d as_of=%s err=%v", partialGeneration, asOf, err)
	}
	var userID int64
	if err := owner.QueryRow(ctx, `SELECT id FROM users WHERE github_id=9`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	api := testdb.API(t, owner)
	principal := testdb.Session(t, owner, userID, installationID)
	load := func(generation int64, wantProvisional bool) json.RawMessage {
		t.Helper()
		var data json.RawMessage
		err := store.WithInstallation(ctx, api, principal, installationID, func(tx pgx.Tx) error {
			boards := make([]json.RawMessage, 0, 3)
			for _, view := range []string{scores.ViewContributors, scores.ViewRepositories, scores.ViewTeams} {
				board, err := scores.LoadSnapshotBoard(ctx, tx, installationID, generation, userID, 0, "default", view)
				if err != nil || board == nil {
					return errors.Join(errors.New("missing "+view+" board"), err)
				}
				boards = append(boards, board)
			}
			var err error
			if data, err = json.Marshal(boards); err != nil {
				return err
			}
			page, found, err := scores.LoadSnapshotPage(ctx, tx, installationID, generation, userID, 0,
				"default", scores.ViewContributors, "", "rank", false, 0, 1)
			if err == nil && found && page.Provisional != wantProvisional {
				return errors.New("snapshot publication label was incorrect")
			}
			return err
		})
		if err != nil || data == nil {
			t.Fatalf("read default generation %d: %s, %v", generation, data, err)
		}
		return data
	}
	partialData := load(partialGeneration, true)
	var finalGeneration int64
	write(func(tx pgx.Tx) error {
		var err error
		finalGeneration, err = contributions.PublishContributionRun(ctx, tx, run.ID, installationID)
		return err
	})
	if finalGeneration != partialGeneration+1 {
		t.Fatalf("same-data finalization needs one new generation: %d -> %d", partialGeneration, finalGeneration)
	}
	load(partialGeneration, true)
	finalWorker := scoring.Worker{Pool: worker, Scorer: runner}
	if err := finalWorker.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: finalGeneration}}); err != nil {
		t.Fatal(err)
	}
	finalData := load(finalGeneration, false)
	var boards [3][]json.RawMessage
	if err := json.Unmarshal(finalData, &boards); err != nil || len(boards[1]) != 2 || !bytes.Equal(finalData, partialData) {
		t.Fatalf("same input scored differently: partial=%s final=%s err=%v", partialData, finalData, err)
	}
}

func TestProvisionalPublicationBooksNewBucketAfterCutoff(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	client, err := queue.NewInsertClient(worker)
	if err != nil {
		t.Fatal(err)
	}
	cutoff := time.Date(2026, 1, 1, 12, 5, 0, 0, time.UTC)
	before := cutoff.Add(-time.Second)
	write := func(fn func(pgx.Tx) error) {
		t.Helper()
		if err := store.WithWorker(ctx, worker, installationID, fn); err != nil {
			t.Fatal(err)
		}
	}
	var run *contributions.ContributionRun
	stage := func(tx pgx.Tx, repositoryID int64) error {
		if _, err := contributions.ClaimRunRepository(ctx, tx, run, repositoryID); err != nil {
			return err
		}
		return contributions.StageContributionPage(ctx, tx, run.ID, repositoryID,
			models.ContributionPage{Next: models.ContributionCursor{Phase: models.PhaseDone}})
	}
	write(func(tx pgx.Tx) error {
		var err error
		run, err = contributions.BeginContributionRun(ctx, tx, installationID, before)
		if err != nil {
			return err
		}
		if err := stage(tx, 101); err != nil {
			return err
		}
		_, err = ingest.PublishReady(ctx, tx, client, run.ID, installationID, func() time.Time { return before })
		return err
	})
	write(func(tx pgx.Tx) error {
		if err := stage(tx, 102); err != nil {
			return err
		}
		// The next publication is open across the cutoff. The due scorer can
		// reserve and read the committed generation before replacement finishes.
		write(func(scoreTx pgx.Tx) error {
			ok, delay, err := scores.ReserveWorkerProvisionalScore(ctx, scoreTx, installationID, cutoff, cutoff)
			if err != nil || !ok || delay != 0 {
				t.Fatalf("due scorer could not reserve its bucket: %t %s %v", ok, delay, err)
			}
			state, err := scores.WorkerScoringState(ctx, scoreTx, installationID)
			if err != nil || state.Generation != 1 {
				t.Fatalf("due scorer saw a different generation: %+v %v", state, err)
			}
			return err
		})
		_, err := ingest.PublishReady(ctx, tx, client, run.ID, installationID, func() time.Time {
			// Move past the cutoff once replacement establishes the new input generation.
			state, err := scores.WorkerScoringState(ctx, tx, installationID)
			if err != nil {
				t.Fatal(err)
			}
			if state.Generation == 1 {
				return before
			}
			return cutoff.Add(time.Second)
		})
		return err
	})
	var jobs int
	var scheduled time.Time
	if err := owner.QueryRow(ctx, `SELECT count(*), max(scheduled_at) FROM river_job
		WHERE kind=$1 AND args->>'installation_id'='11'`, queue.ScoreProvisional{}.Kind()).Scan(&jobs, &scheduled); err != nil {
		t.Fatal(err)
	}
	if jobs != 2 || !scheduled.Equal(cutoff.Add(5*time.Minute)) {
		t.Fatalf("new generation reused a bucket already read: jobs=%d latest=%s", jobs, scheduled)
	}
}

func TestProvisionalScoringClaimAndMonotonicPublication(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	previous := queue.ProvisionalScoreBucketEnd(base)
	newest := queue.ProvisionalScoreBucketEnd(previous)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, data_as_of, input_provisional, provisional_bucket)
		VALUES (11, 3, $1, true, $2)`, base, newest); err != nil {
		t.Fatal(err)
	}
	claim := func(bucket, now time.Time, want bool, wantDelay time.Duration) {
		t.Helper()
		var reserved bool
		var delay time.Duration
		err := store.WithWorker(ctx, worker, installationID, func(tx pgx.Tx) error {
			var err error
			reserved, delay, err = scores.ReserveWorkerProvisionalScore(ctx, tx, installationID, bucket, now)
			return err
		})
		if err != nil || reserved != want || delay != wantDelay {
			t.Fatalf("claim bucket %s at %s = %t, %s, %v; want %t, %s", bucket, now, reserved, delay, err, want, wantDelay)
		}
	}
	claim(base, previous.Add(time.Second), false, 0)
	claim(previous, previous.Add(time.Second), true, 0)
	// An errored attempt cannot claim twice in the same interval. The next
	// bucket remains eligible, and the older retry cannot consume its slot.
	claim(previous, previous.Add(2*time.Second), false, newest.Sub(previous)-2*time.Second)
	claim(previous, newest, false, 0)
	claim(newest, newest, true, 0)
	claim(newest, queue.ProvisionalScoreBucketEnd(newest), true, 0)

	writePartial := func(generation int64) error {
		return store.WithWorker(ctx, worker, installationID, func(tx pgx.Tx) error {
			return scores.StoreWorkerProvisionalSnapshot(ctx, tx, installationID, generation, base, json.RawMessage(`{"partial":true}`))
		})
	}
	if err := writePartial(2); err != nil {
		t.Fatalf("generation advancement starved completed provisional score: %v", err)
	}
	if _, err := owner.Exec(ctx, `UPDATE scoring_state SET generation=4, input_provisional=false WHERE installation_id=11`); err != nil {
		t.Fatal(err)
	}
	if err := writePartial(3); err != nil {
		t.Fatalf("finalization without a newer score lost completed provisional score: %v", err)
	}
	writeFinal := func(generation int64) error {
		return store.WithWorker(ctx, worker, installationID, func(tx pgx.Tx) error {
			return scores.StoreWorkerSnapshot(ctx, tx, installationID, generation, base, json.RawMessage(`{"final":true}`))
		})
	}
	if err := writeFinal(3); !errors.Is(err, scores.ErrStaleGeneration) {
		t.Fatalf("final worker lost strict generation CAS: %v", err)
	}
	if err := writeFinal(4); err != nil {
		t.Fatal(err)
	}
	for _, generation := range []int64{3, 4} {
		if err := writePartial(generation); !errors.Is(err, scores.ErrStaleGeneration) {
			t.Fatalf("provisional generation %d supplanted final score: %v", generation, err)
		}
	}
	var generation int64
	var provisional bool
	if err := owner.QueryRow(ctx, `SELECT state.scored_generation, snapshot.provisional FROM scoring_state state
		JOIN score_snapshots snapshot ON snapshot.installation_id=state.installation_id AND snapshot.generation=state.scored_generation
		WHERE state.installation_id=11`).Scan(&generation, &provisional); err != nil || generation != 4 || provisional {
		t.Fatalf("final result not retained: generation=%d, provisional=%t, err=%v", generation, provisional, err)
	}
}

func TestProvisionalScoringPreservesPublicSnapshot(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	finalAsOf := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	provisionalAsOf := finalAsOf.Add(time.Hour)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, last_ingested_at, data_as_of, input_version)
		VALUES (11, 1, 1, $1, $1, 3)`, finalAsOf); err != nil {
		t.Fatal(err)
	}
	if err := store.WithWorker(ctx, worker, installationID, func(tx pgx.Tx) error {
		if err := scores.StoreWorkerPublicSnapshot(ctx, tx, installationID, 1, finalAsOf, json.RawMessage(`{"contributors":[],"repositories":[]}`)); err != nil {
			return err
		}
		return scores.StoreWorkerSnapshot(ctx, tx, installationID, 1, finalAsOf, json.RawMessage(`{"contributors":[],"repositories":[],"teams":[]}`))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE scoring_state SET generation = 2, data_as_of = $1, input_provisional = true WHERE installation_id = 11`, provisionalAsOf); err != nil {
		t.Fatal(err)
	}
	if err := store.WithWorker(ctx, worker, installationID, func(tx pgx.Tx) error {
		return scores.StoreWorkerProvisionalSnapshot(ctx, tx, installationID, 2, provisionalAsOf, json.RawMessage(`{"contributors":[],"repositories":[],"teams":[]}`))
	}); err != nil {
		t.Fatal(err)
	}
	pub, err := scores.GetPublicScoringState(ctx, owner, installationID)
	if err != nil {
		t.Fatal(err)
	}
	if pub.ScoredGeneration != 1 || pub.DataAsOf == nil || !pub.DataAsOf.Equal(finalAsOf) {
		t.Fatalf("public scoring state = %+v, want generation 1 as_of %s", pub, finalAsOf)
	}
}

func TestProvisionalGenerationAfterFinishedBucketGetsNewBucket(t *testing.T) {
	owner, worker := newProvisionalFixture(t)
	ctx := t.Context()
	client, err := queue.NewInsertClient(worker)
	if err != nil {
		t.Fatal(err)
	}
	finished := queue.ProvisionalScoreBucketEnd(time.Now()).Add(-10 * time.Minute)
	if _, err := owner.Exec(ctx, `INSERT INTO scoring_state (installation_id, generation, scored_generation, data_as_of, input_version, input_provisional, provisional_bucket)
		VALUES (11, 3, 2, $1, $2, true, $1)`, finished, contributions.InputVersion); err != nil {
		t.Fatal(err)
	}
	// The job of the stored bucket already scored generation 2.
	if err := store.WithWorker(ctx, worker, installationID, func(tx pgx.Tx) error {
		_, err := client.InsertTx(ctx, tx, queue.ScoreProvisional{InstallationID: installationID, Bucket: finished}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `UPDATE river_job SET state = 'completed', attempted_at = now(), finalized_at = now() WHERE kind = $1`,
		queue.ScoreProvisional{}.Kind()); err != nil {
		t.Fatal(err)
	}
	// Generation 3 comes from a change that asks for a final score while input is provisional.
	w := scoring.Worker{Pool: worker, Scorer: scorer.New(os.Getenv("SCORING_BIN"), 1, time.Minute)}
	if err := w.Work(ctx, &river.Job[queue.ScoreOrganization]{Args: queue.ScoreOrganization{InstallationID: installationID, Generation: 3}}); err != nil {
		t.Fatal(err)
	}
	var stored time.Time
	var pending int
	if err := owner.QueryRow(ctx, `SELECT s.provisional_bucket, (SELECT count(*) FROM river_job j WHERE j.kind = $1 AND j.state <> 'completed'
			AND (j.args->>'bucket')::timestamptz = s.provisional_bucket)
		FROM scoring_state s WHERE s.installation_id = 11`, queue.ScoreProvisional{}.Kind()).Scan(&stored, &pending); err != nil {
		t.Fatal(err)
	}
	if !stored.After(finished) || pending != 1 {
		t.Fatalf("generation 3 has no provisional score waiting: bucket=%s pending=%d", stored, pending)
	}
}
