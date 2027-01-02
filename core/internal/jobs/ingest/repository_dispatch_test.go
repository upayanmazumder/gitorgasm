package ingest

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type repositoryFixture struct {
	owner, worker *pgxpool.Pool
	client        *river.Client[pgx.Tx]
	run           *contributions.ContributionRun
}

func newRepositoryFixture(t *testing.T, repos ...models.Repository) repositoryFixture {
	t.Helper()
	owner := testdb.New(t)
	worker := testdb.Worker(t, owner)
	client, err := queue.NewInsertClient(worker)
	if err != nil {
		t.Fatal(err)
	}
	f := repositoryFixture{owner: owner, worker: worker, client: client}
	f.exec(t, `INSERT INTO accounts (github_id, login, type) VALUES (1, 'org', 'Organization'), (2, 'foreign', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all'), (22, 2, 'all');
		INSERT INTO repositories (github_id, installation_id, owner_id, name, full_name, private, fork, archived, synced_at)
		VALUES (99, 22, 2, 'repo', 'foreign/repo', false, false, false, now())`)
	now := time.Now().UTC()
	for i := range repos {
		repos[i].Owner = models.Owner{ID: 1, Login: "org"}
	}
	err = store.WithWorker(t.Context(), worker, 11, func(tx pgx.Tx) error {
		if err := tenancy.UpsertRepositories(t.Context(), tx, 11, repos, now); err != nil {
			return err
		}
		f.run, err = contributions.BeginContributionRun(t.Context(), tx, 11, now)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (f repositoryFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f repositoryFixture) dispatch(t *testing.T, coordinatorID int64) (time.Duration, bool) {
	t.Helper()
	var wait time.Duration
	var incomplete bool
	err := store.WithWorker(t.Context(), f.worker, f.run.InstallationID, func(tx pgx.Tx) error {
		var err error
		wait, incomplete, _, err = DispatchRepositories(t.Context(), tx, f.client, f.run, coordinatorID)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return wait, incomplete
}

func (f repositoryFixture) job(t *testing.T, repositoryID int64) *river.Job[queue.IngestRepository] {
	t.Helper()
	job, err := f.client.JobGet(t.Context(), f.jobID(t, repositoryID))
	if err != nil {
		t.Fatal(err)
	}
	return &river.Job[queue.IngestRepository]{JobRow: job, Args: queue.IngestRepository{
		InstallationID: f.run.InstallationID, RunID: f.run.ID, RepositoryID: repositoryID,
	}}
}

func (f repositoryFixture) jobID(t *testing.T, repositoryID int64) int64 {
	t.Helper()
	var id int64
	err := f.owner.QueryRow(t.Context(), `SELECT river_job_id FROM contribution_run_repositories
		WHERE run_id = $1 AND repository_id = $2`, f.run.ID, repositoryID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (f repositoryFixture) currentlyDispatched(t *testing.T) []int64 {
	t.Helper()
	rows, err := f.owner.Query(t.Context(), `SELECT rr.repository_id FROM contribution_run_repositories rr
		JOIN river_job j ON j.id = rr.river_job_id WHERE rr.run_id = $1
		AND j.state IN ('available', 'pending', 'retryable', 'running', 'scheduled') ORDER BY j.id`, f.run.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRepositoryDispatchPrefersSmallerAndFreesPausedSlot(t *testing.T) {
	var small int64
	large := int64(500)
	f := newRepositoryFixture(t,
		models.Repository{ID: 10, Name: "unknown", FullName: "org/unknown"},
		models.Repository{ID: 20, Name: "large", FullName: "org/large", Size: &large},
		models.Repository{ID: 40, Name: "a", FullName: "org/a", Size: &small},
		models.Repository{ID: 30, Name: "z", FullName: "org/z", Size: &small},
	)
	const coordinatorID = 500
	old, err := f.client.Insert(t.Context(), queue.IngestRepository{
		InstallationID: 11, RunID: f.run.ID - 1, RepositoryID: 20,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.dispatch(t, coordinatorID)
	if got := f.currentlyDispatched(t); !slices.Equal(got, []int64{30}) {
		t.Fatalf("window with a stale queued job = %v; want just the first repo", got)
	}
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, old.Job.ID)
	f.dispatch(t, coordinatorID)
	if got := f.currentlyDispatched(t); !slices.Equal(got, []int64{30, 40}) {
		t.Fatalf("initial bounded window = %v; want smaller then stable ID", got)
	}
	// A failed or paused child must not overtake never-dispatched candidates.
	f.exec(t, `UPDATE river_job SET state = 'discarded', finalized_at = now() WHERE id = $1`, f.jobID(t, 30))
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, f.jobID(t, 40))
	f.dispatch(t, coordinatorID)
	if got := f.currentlyDispatched(t); !slices.Equal(got, []int64{20, 10}) {
		t.Fatalf("refilled bounded window = %v; want remaining known then unknown", got)
	}
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id IN ($1, $2)`, f.jobID(t, 20), f.jobID(t, 10))
	f.exec(t, `UPDATE contribution_run_repositories SET phase = 'done' WHERE run_id = $1 AND repository_id IN (10, 20, 40)`, f.run.ID)
	if wait, incomplete := f.dispatch(t, coordinatorID); wait != 0 || !incomplete {
		t.Fatalf("discarded repo produced coverage: wait = %s, incomplete = %v", wait, incomplete)
	}
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now() WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	f.dispatch(t, coordinatorID+1)
	if got := f.currentlyDispatched(t); !slices.Equal(got, []int64{30}) {
		t.Fatalf("new coordinator did not resume failed repository: %v", got)
	}
}

func TestRepositoryJobRejectsForeignAndRevokedAssignments(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	f.dispatch(t, 500)
	job := f.job(t, 30)
	job.Args.RepositoryID = 99
	worker := &RepositoryWorker{Pool: f.worker, Now: time.Now}
	if err := worker.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	job.Args.RepositoryID = 30
	job.Args.RunID++
	if err := worker.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	job.Args.RunID--
	f.exec(t, `UPDATE installations SET deleted_at = now() WHERE github_id = 11`)
	if err := worker.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	var phase string
	err := f.owner.QueryRow(t.Context(), `SELECT phase FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&phase)
	if err != nil || phase != models.PhaseCommits {
		t.Fatalf("rejected jobs changed owned checkpoint: phase = %q, err = %v", phase, err)
	}
	err = f.owner.QueryRow(t.Context(), `SELECT phase FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 99`, f.run.ID).Scan(&phase)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("foreign checkpoint exists: phase = %q, err = %v", phase, err)
	}
}
