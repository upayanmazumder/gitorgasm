package maintenance

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type privateJob struct{}

func (privateJob) Kind() string { return "tenant-private-kind" }

func TestJobMetricsAggregatesAvailableAndActiveSyncs(t *testing.T) {
	pool := testdb.New(t)
	system := NewSystem(testdb.System(t, pool))
	ctx := t.Context()
	client, err := river.NewClient(riverpgxv5.New(testdb.Worker(t, pool)), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for id, opts := range map[int64]*river.InsertOpts{
		1: nil,
		2: nil,
		3: {Pending: true},
		4: {ScheduledAt: time.Now().Add(time.Hour)},
	} {
		if _, err := client.Insert(ctx, queue.SyncInstallation{InstallationID: id}, opts); err != nil {
			t.Fatal(err)
		}
	}
	inserted, err := client.Insert(ctx, privateJob{}, &river.InsertOpts{Queue: "tenant-private-queue"})
	if err != nil {
		t.Fatal(err)
	}
	retryAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	scheduledAt := retryAt.Add(30 * time.Minute)
	if _, err := pool.Exec(ctx, `
		UPDATE river_job SET state='retryable', scheduled_at=$1 WHERE args->>'installation_id' = '3'`, retryAt); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO river_job (kind, queue, state, scheduled_at, max_attempts, args)
		VALUES ('private-future', 'future-queue', 'retryable', now() + interval '2 hours', 8, '{}'),
		       ('private-pending', 'pending-queue', 'pending', now() - interval '2 hours', 8, '{}'),
		       ('score_organization', $1, 'scheduled', $2, 8, '{}')`, queue.Scoring, scheduledAt,
	); err != nil {
		t.Fatal(err)
	}
	created := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	oldestSuccess := created.Add(time.Hour)
	for id := int64(1); id <= 5; id++ {
		if err := tenancy.UpsertInstallation(ctx, pool, &models.Installation{ID: id, RepositorySelection: "all", Account: &models.Account{ID: 100 + id, Login: string(rune('a' + id)), Type: "Organization"}}); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE installations SET created_at = $2 WHERE github_id = $1`, id, created); err != nil {
			t.Fatal(err)
		}
	}
	for id, at := range map[int64]time.Time{1: oldestSuccess, 2: oldestSuccess.Add(time.Hour), 4: created.Add(-time.Hour), 5: created.Add(-2 * time.Hour)} {
		if _, err := pool.Exec(ctx, `INSERT INTO sync_state (installation_id, last_succeeded_at) VALUES ($1, $2)`, id, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `UPDATE installations SET suspended_at = now() WHERE github_id = 4`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE installations SET deleted_at = now() WHERE github_id = 5`); err != nil {
		t.Fatal(err)
	}
	snapshot, err := system.JobMetrics(ctx, []string{"sync_installation"}, []string{queue.GitHub, queue.Scoring})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.OldestSyncSuccess == nil || !snapshot.OldestSyncSuccess.Equal(oldestSuccess) || snapshot.OldestSyncAnchor == nil || !snapshot.OldestSyncAnchor.Equal(created) || snapshot.NeverSynced != 1 {
		t.Fatalf("sync aggregates = %+v", snapshot)
	}
	counts := make(map[string]int64)
	for _, item := range snapshot.Available {
		counts[item.Kind+":"+item.Queue] = item.Count
	}
	if len(counts) != 2 || counts["sync_installation:"+queue.GitHub] != 2 || counts["other:other"] != 1 {
		t.Fatalf("available aggregates = %v", counts)
	}
	due := make(map[string]time.Time)
	for _, item := range snapshot.Due {
		due[item.Queue] = item.ScheduledAt
	}
	if len(due) != 3 || !due[queue.GitHub].Equal(retryAt) ||
		!due[queue.Scoring].Equal(scheduledAt) || !due["other"].Equal(inserted.Job.ScheduledAt) {
		t.Fatalf("oldest due jobs = %v", due)
	}
	if _, err := pool.Exec(ctx, `UPDATE installations SET deleted_at = now()`); err != nil {
		t.Fatal(err)
	}
	snapshot, err = system.JobMetrics(ctx, nil, nil)
	if err != nil || snapshot.OldestSyncSuccess != nil || snapshot.OldestSyncAnchor != nil || snapshot.NeverSynced != 0 {
		t.Fatalf("no active installations = %+v, %v", snapshot, err)
	}
}

func TestCheckpointStallIgnoresWaitingJobsAndClearsAfterProgress(t *testing.T) {
	pool := testdb.New(t)
	system := NewSystem(testdb.System(t, pool))
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id,login,type) VALUES (100,'active','Organization'), (200,'waiting','Organization');
		INSERT INTO installations (github_id,account_id,repository_selection) VALUES (10,100,'all'), (20,200,'all');
		INSERT INTO repositories (github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at)
		  VALUES (1000,10,100,'api','active/api',false,false,false,now()), (2000,20,200,'api','waiting/api',false,false,false,now());
		INSERT INTO contribution_runs (installation_id,window_end,input_version) VALUES (10,now(),3), (20,now(),3);
		INSERT INTO contribution_run_repositories (run_id,repository_id,commits_since,activity_since,phase,checkpoint_at)
		  SELECT id, installation_id*100, now(), now(), 'commits', now()-interval '30 minutes' FROM contribution_runs;
		INSERT INTO river_job (kind,args,max_attempts,state,attempt,attempted_at)
		  VALUES ('ingest_contributions','{"installation_id":10}',8,'running',1,now()-interval '20 minutes'),
		         ('ingest_contributions','{"installation_id":20}',8,'scheduled',1,now()-interval '25 minutes'),
		         ('ingest_incremental','{"installation_id":10}',8,'running',1,now()-interval '25 minutes');`); err != nil {
		t.Fatal(err)
	}
	stale, err := system.JobMetrics(ctx, nil, nil)
	if err != nil || stale.StalledIngestions != 1 || stale.OldestIngestCheckpoint == nil {
		t.Fatalf("stalled status = %+v, %v", stale, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE contribution_run_repositories SET item_id='advanced' WHERE repository_id=1000`); err != nil {
		t.Fatal(err)
	}
	resumed, err := system.JobMetrics(ctx, nil, nil)
	if err != nil || resumed.StalledIngestions != 0 || resumed.OldestIngestCheckpoint == nil ||
		!resumed.OldestIngestCheckpoint.After(*stale.OldestIngestCheckpoint) {
		t.Fatalf("resumed status = %+v, %v", resumed, err)
	}
}

// The backlog is a global aggregate of active installations' live repositories; its age comes from the first
// request, which later deliveries do not move, and it leaves out quarantined sources.
func TestDirtySourceBacklogCountsStatesAndAgesFromTheFirstRequest(t *testing.T) {
	pool := testdb.New(t)
	system := NewSystem(testdb.System(t, pool))
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id,login,type) VALUES (100,'acme','Organization'), (200,'paused','Organization');
		INSERT INTO installations (github_id,account_id,repository_selection) VALUES (10,100,'all'), (20,200,'all');
		INSERT INTO repositories (github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at)
		  VALUES (1000,10,100,'api','acme/api',false,false,false,now()), (1001,10,100,'old','acme/old',false,false,false,now()),
		         (2000,20,200,'api','paused/api',false,false,false,now());
		INSERT INTO contribution_dirty_sources (installation_id,repository_id,source_scope,event_time,requested_at,first_requested_at,retry_at,quarantined_at,last_error_code)
		  VALUES (10,1000,'issue:1',now(),now(),now()-interval '3 days',NULL,NULL,NULL),
		         (10,1000,'issue:2',now(),now(),now()-interval '1 day',now()-interval '1 minute',NULL,'github_forbidden'),
		         (10,1000,'issue:3',now(),now(),now()-interval '2 days',now()+interval '1 hour',NULL,'github_forbidden'),
		         (10,1000,'issue:4',now(),now(),now()-interval '9 days',NULL,now(),'invalid_object'),
		         (10,1000,'issue:5',now(),now(),now()-interval '9 days',NULL,now(),'tenant-private-code'),
		         (10,1001,'issue:6',now(),now(),now()-interval '30 days',NULL,NULL,NULL),
		         (20,2000,'issue:7',now(),now(),now()-interval '30 days',NULL,NULL,NULL);
		UPDATE repositories SET deleted_at = now() WHERE github_id = 1001;
		UPDATE installations SET suspended_at = now() WHERE github_id = 20;`); err != nil {
		t.Fatal(err)
	}
	snapshot, err := system.JobMetrics(ctx, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	backlog := snapshot.DirtySources
	if backlog.Pending != 2 || backlog.Backoff != 1 || len(backlog.Quarantined) != 2 ||
		backlog.Quarantined["invalid_object"] != 1 || backlog.Quarantined["other"] != 1 {
		t.Fatalf("backlog = %+v", backlog)
	}
	if backlog.OldestPending == nil || time.Since(*backlog.OldestPending) < 71*time.Hour || time.Since(*backlog.OldestPending) > 73*time.Hour {
		t.Fatalf("oldest pending = %v, want about three days ago", backlog.OldestPending)
	}
	if backlog.OldestBackoff == nil || time.Since(*backlog.OldestBackoff) < 47*time.Hour || time.Since(*backlog.OldestBackoff) > 49*time.Hour {
		t.Fatalf("oldest backoff = %v, want about two days ago", backlog.OldestBackoff)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM contribution_dirty_sources WHERE quarantined_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	if snapshot, err = system.JobMetrics(ctx, nil, nil); err != nil || snapshot.DirtySources.OldestPending != nil ||
		snapshot.DirtySources.OldestBackoff != nil || snapshot.DirtySources.Pending+snapshot.DirtySources.Backoff != 0 {
		t.Fatalf("quarantine-only backlog = %+v, %v; want no unresolved age", snapshot.DirtySources, err)
	}
}

// An open run that stops making progress counts as idle whatever its job does: retrying, backing off or gone.
// The checkpoint stall keeps its meaning: only running attempts count there.
func TestIdleRunsDoNotRequireARunningJob(t *testing.T) {
	pool := testdb.New(t)
	system := NewSystem(testdb.System(t, pool))
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id,login,type) VALUES (100,'acme','Organization');
		INSERT INTO installations (github_id,account_id,repository_selection) VALUES (10,100,'all');
		INSERT INTO repositories (github_id,installation_id,owner_id,name,full_name,private,fork,archived,synced_at)
		  VALUES (1000,10,100,'api','acme/api',false,false,false,now()), (1001,10,100,'web','acme/web',false,false,false,now());
		INSERT INTO river_job (kind,args,max_attempts,state,attempt,attempted_at,scheduled_at)
		  VALUES ('ingest_incremental','{"installation_id":10}',8,'retryable',3,now()-interval '1 minute',now()+interval '5 minutes');`); err != nil {
		t.Fatal(err)
	}
	var runID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO contribution_runs (installation_id,window_end,input_version,started_at,source_repository_id,source_scope,dirty_revision)
		  VALUES (10,now(),$1,now()-interval '7 hours',1000,'issue:1',1) RETURNING id`, contributions.InputVersion).Scan(&runID); err != nil {
		t.Fatal(err)
	}
	// Two repositories of one run still count one run.
	if _, err := pool.Exec(ctx, `INSERT INTO contribution_run_repositories (run_id,repository_id,commits_since,activity_since,phase,checkpoint_at)
		VALUES ($1,1000,now(),now(),'issues',now()-interval '7 hours'), ($1,1001,now(),now(),'issues',now()-interval '8 hours')`, runID); err != nil {
		t.Fatal(err)
	}
	idle := func(wantIdle, wantStalled int64) {
		t.Helper()
		snapshot, err := system.JobMetrics(ctx, nil, nil)
		if err != nil || snapshot.IdleRuns != wantIdle || snapshot.StalledIngestions != wantStalled {
			t.Fatalf("idle = %d, stalled = %d, %v; want %d, %d", snapshot.IdleRuns, snapshot.StalledIngestions, err, wantIdle, wantStalled)
		}
	}
	idle(1, 0)
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'discarded', finalized_at = now()`); err != nil {
		t.Fatal(err)
	}
	idle(1, 0)
	// A running attempt is judged by its own checkpoint window and is not idle.
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'running', finalized_at = NULL, attempted_at = now() - interval '20 minutes'`); err != nil {
		t.Fatal(err)
	}
	idle(0, 1)
	if _, err := pool.Exec(ctx, `UPDATE river_job SET state = 'scheduled', attempted_at = now() - interval '1 hour';
		UPDATE contribution_run_repositories SET checkpoint_at = now() - interval '1 hour'`); err != nil {
		t.Fatal(err)
	}
	idle(0, 0)
}

type failingQueries struct {
	store.DBTX
	match string
}

func (f failingQueries) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.Contains(sql, f.match) {
		return nil, errors.New("permission denied")
	}
	return f.DBTX.Query(ctx, sql, args...)
}

// One failing query fails only its part; the others are still measured.
func TestJobMetricsPartsFailIndependently(t *testing.T) {
	pool := testdb.New(t)
	system := testdb.System(t, pool)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO accounts (github_id,login,type) VALUES (100,'acme','Organization');
		INSERT INTO installations (github_id,account_id,repository_selection) VALUES (10,100,'all');`); err != nil {
		t.Fatal(err)
	}
	snapshot, err := jobMetrics(ctx, failingQueries{DBTX: system, match: "contribution_dirty_sources"}, nil, nil)
	if err == nil || !strings.Contains(err.Error(), SampleDirty) {
		t.Fatalf("error = %v, want the dirty-source part named", err)
	}
	if !reflect.DeepEqual(snapshot.Failed, []string{SampleDirty}) || snapshot.NeverSynced != 1 {
		t.Fatalf("failed = %v, never synced = %d; want only the dirty-source part failed", snapshot.Failed, snapshot.NeverSynced)
	}
}
