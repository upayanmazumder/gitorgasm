package maintenance

import (
	"context"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type privateJob struct{}

func (privateJob) Kind() string { return "tenant-private-kind" }

func TestJobMetricsAggregatesAvailableAndActiveSyncs(t *testing.T) {
	pool := testdb.New(t)
	system := NewSystem(testdb.System(t, pool))
	ctx := context.Background()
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
