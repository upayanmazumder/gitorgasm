package contributions_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

func TestRepositoryPublicationSurvivesRetryAndFinalizesIncompleteCoverage(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	run := f.begin(t, sourceTime.Add(time.Hour))
	for _, id := range []int64{101, 102} {
		f.claim(t, run, id)
	}
	f.exec(t, `INSERT INTO contribution_events (installation_id, repository_id, event_id, user_id, user_login, kind, occurred_at, is_bot)
		VALUES (11, 101, 'obsolete', 1001, 'alice', 'commit', $1, false), (11, 102, 'retained', 1002, 'bob', 'review', $1, false)`, sourceTime)
	f.stage(t, run.ID, 101, models.ContributionPage{Events: []models.Contribution{contribution("published", "commit", "commits", sourceTime)}, Next: models.ContributionCursor{Phase: models.PhaseDone}})
	pending := contribution("unfinished", "commit", "commits", sourceTime)
	pending.RepositoryID = 102
	f.stage(t, run.ID, 102, models.ContributionPage{Events: []models.Contribution{pending}, Next: models.ContributionCursor{Phase: "pulls"}})
	bucket := sourceTime.Add(5 * time.Minute)
	abort := errors.New("abort publication transaction")
	publish := func(end error) (int, bool, error) {
		var count int
		var booked *time.Time
		err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
			var err error
			count, booked, err = contributions.PublishContributionBatch(ctx, tx, run.ID, 11, func() time.Time { return bucket }, 1)
			if err != nil {
				return err
			}
			return end
		})
		return count, booked != nil, err
	}
	if n, schedule, err := publish(abort); n != 1 || !schedule || !errors.Is(err, abort) {
		t.Fatalf("aborted publication = %d, %t, %v", n, schedule, err)
	}
	if got := f.ids(t); !slices.Equal(got, []string{"obsolete", "retained"}) {
		t.Fatalf("rolled-back publication changed events: %v", got)
	}
	if n, schedule, err := publish(nil); n != 1 || !schedule || err != nil {
		t.Fatalf("retry publication = %d, %t, %v", n, schedule, err)
	}
	if n, schedule, err := publish(nil); n != 0 || schedule || err != nil {
		t.Fatalf("duplicate publication = %d, %t, %v", n, schedule, err)
	}
	if got := f.ids(t); !slices.Equal(got, []string{"published", "retained"}) {
		t.Fatalf("partial publication changed unfinished history: %v", got)
	}
	var generation, staged, events, rollup int64
	var provisional, published bool
	var dataAsOf time.Time
	var coverage *time.Time
	if err := f.pool.QueryRow(ctx, `SELECT s.generation, s.input_provisional, s.data_as_of, s.last_ingested_at,
		(SELECT count(*) FROM staged_contributions WHERE run_id=rr.run_id AND repository_id=102),
		rr.published_at IS NOT NULL AND NOT EXISTS (
			SELECT FROM staged_contributions WHERE run_id=rr.run_id AND repository_id=rr.repository_id), rr.events_collected,
		(SELECT event_count FROM contribution_daily_rollups WHERE installation_id=11 AND repository_id=101)
		FROM scoring_state s JOIN contribution_run_repositories rr ON rr.run_id=$1 AND rr.repository_id=101
		WHERE s.installation_id=11`, run.ID).Scan(&generation, &provisional, &dataAsOf, &coverage, &staged, &published, &events, &rollup); err != nil {
		t.Fatal(err)
	}
	if !provisional || !published || events != 1 || rollup != 1 || staged != 1 || coverage != nil || !dataAsOf.Equal(run.WindowEnd) {
		t.Fatalf("partial coverage/marker/rollup inconsistent: %t %t %d %d %d %v %v", provisional, published, events, rollup, staged, coverage, dataAsOf)
	}
	// A rolling pre-publication worker may try to replay a done repository after
	// its staging was cleared. Reject its close and roll back the entire attempt.
	err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM contribution_events WHERE installation_id=11 AND repository_id=101`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE contribution_runs SET completed_at=now() WHERE id=$1`, run.ID)
		return err
	})
	var dbErr *pgconn.PgError
	if !errors.As(err, &dbErr) || dbErr.Code != "55000" {
		t.Fatalf("old worker replay was not rejected: %v", err)
	}
	err = store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO score_snapshots (installation_id,generation,query_key,result)
			VALUES (11,$1,'default','{}')`, generation)
		return err
	})
	if !errors.As(err, &dbErr) || dbErr.Code != "55000" {
		t.Fatalf("old default writer labelled partial input as final: %v", err)
	}
	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		_, err := contributions.PublishContributionRun(ctx, tx, run.ID, 11)
		return err
	}); !errors.Is(err, contributions.ErrIncomplete) {
		t.Fatalf("unfinished run finalized: %v", err)
	}
	if err := store.WithWorker(ctx, f.worker, 11, func(tx pgx.Tx) error {
		return contributions.SkipRunRepository(ctx, tx, run.ID, 102)
	}); err != nil {
		t.Fatal(err)
	}
	if got := f.publish(t, run.ID); got != generation+1 {
		t.Fatalf("incomplete ending did not create one final generation: %d -> %d", generation, got)
	}
	var code string
	if err := f.pool.QueryRow(ctx, `SELECT input_provisional, last_error FROM scoring_state WHERE installation_id=11`).Scan(&provisional, &code); err != nil || provisional || code != "incomplete_repository_coverage" {
		t.Fatalf("final input status = %t, %q, %v", provisional, code, err)
	}
	if got := f.ids(t); !slices.Equal(got, []string{"published", "retained"}) {
		t.Fatalf("finalization repeated replacement after staging was cleared: %v", got)
	}
}
