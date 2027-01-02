package obs

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
)

const jobSampleInterval = 15 * time.Second

var knownJobs = []river.JobArgs{
	queue.ProcessWebhook{}, queue.SyncInstallation{},
	queue.IngestContributions{}, queue.IngestIncremental{},
	queue.IngestRepository{}, queue.ScoreProvisional{},
	queue.SyncPeople{}, queue.ScoreOrganization{},
	queue.CollectPublicReport{}, queue.AdministerOrganization{},
	queue.Reconcile{}, queue.PurgeSessions{},
	queue.PurgeWebhookDeliveries{}, queue.PurgePublicReports{},
	queue.NotifyInstallation{}, queue.NotifyAnnouncement{},
	queue.NotifyUser{}, queue.PollReleases{},
	queue.WeeklyDigest{}, queue.PurgeNotifications{},
}

var knownJobKinds = func() []string {
	kinds := make([]string, len(knownJobs))
	for i, job := range knownJobs {
		kinds[i] = job.Kind()
	}
	return kinds
}()

// jobQueue is the queue a kind is inserted on by default.
func jobQueue(job river.JobArgs) string {
	if withOpts, ok := job.(river.JobArgsWithInsertOpts); ok && withOpts.InsertOpts().Queue != "" {
		return withOpts.InsertOpts().Queue
	}
	return river.QueueDefault
}

var knownJobQueues = []string{river.QueueDefault, queue.GitHub, queue.RepositoryIngestion, queue.Scoring, queue.Administration, queue.Public}

type jobSubscriber interface {
	SubscribeConfig(*river.SubscribeConfig) (<-chan *river.Event, func())
}

// ObserveJobs subscribes synchronously before River starts and samples every fifteen seconds.
// Stop River before invoking the returned idempotent stop function, which joins both goroutines.
func ObserveJobs(ctx context.Context, client *river.Client[pgx.Tx], system *maintenance.System, log *slog.Logger) (func(), error) {
	return observeJobs(ctx, client, func(ctx context.Context) (maintenance.JobMetricsSnapshot, error) {
		return system.JobMetrics(ctx, knownJobKinds, knownJobQueues)
	}, log, prometheus.DefaultRegisterer)
}

func observeJobs(ctx context.Context, client jobSubscriber, sample func(context.Context) (maintenance.JobMetricsSnapshot, error), log *slog.Logger, reg prometheus.Registerer) (func(), error) {
	metrics, err := newJobMetrics(reg)
	if err != nil {
		return nil, err
	}
	// River can deliver completion batches of 5,000; do not block consumption on SQL.
	events, unsubscribe := client.SubscribeConfig(&river.SubscribeConfig{ChanSize: 10_000, Kinds: []river.EventKind{
		river.EventKindJobCompleted, river.EventKindJobFailed, river.EventKindJobCancelled,
		river.EventKindJobSnoozed, river.EventKindJobInterrupted,
	}})
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		defer cancel()
		defer unsubscribe()
		for {
			select {
			case <-ctx.Done():
				unsubscribe()
				for event := range events {
					metrics.observe(event)
				}
				return
			case event, ok := <-events:
				if !ok {
					return
				}
				metrics.observe(event)
			}
		}
	})
	wg.Go(func() {
		ticker := time.NewTicker(jobSampleInterval)
		defer ticker.Stop()
		var lastStallWarning time.Time
		for {
			if ctx.Err() != nil {
				return
			}
			sampleCtx, sampleCancel := context.WithTimeout(ctx, 5*time.Second)
			snapshot, err := sample(sampleCtx)
			sampleCancel()
			if ctx.Err() != nil {
				return
			}
			now := time.Now()
			failed := failedParts(snapshot, err)
			metrics.sample(snapshot, failed, now)
			if err == nil {
				metrics.lastSuccess.Set(float64(now.Unix()))
			} else {
				log.WarnContext(ctx, "job metrics sample failed", append([]any{"failed_parts", failed}, sampleErrorAttrs(err)...)...)
			}
			if !slices.Contains(failed, maintenance.SampleIngestion) {
				if snapshot.StalledIngestions == 0 {
					lastStallWarning = time.Time{}
				} else if now.Sub(lastStallWarning) >= 30*time.Minute {
					log.WarnContext(ctx, "ingestion checkpoints stopped advancing", "stalled_ingestions", snapshot.StalledIngestions)
					lastStallWarning = now
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	return func() { cancel(); wg.Wait() }, nil
}

// failedParts names the parts a sample did not measure; an error that names none fails them all.
func failedParts(snapshot maintenance.JobMetricsSnapshot, err error) []string {
	switch {
	case err == nil:
		return nil
	case len(snapshot.Failed) == 0:
		return maintenance.SampleParts
	default:
		return snapshot.Failed
	}
}

func boundedJobLabel(value string, known []string) string {
	if slices.Contains(known, value) {
		return value
	}
	return "other"
}

func (m *jobMetrics) observe(event *river.Event) {
	if event == nil || event.Job == nil {
		return
	}
	var outcome string
	switch event.Kind {
	case river.EventKindJobCompleted:
		outcome = "completed"
	case river.EventKindJobFailed:
		switch event.Job.State {
		case rivertype.JobStateDiscarded:
			outcome = "discarded"
		case rivertype.JobStateRetryable, rivertype.JobStateAvailable:
			outcome = "retryable"
		default:
			return
		}
	case river.EventKindJobSnoozed:
		outcome = "snoozed"
	case river.EventKindJobInterrupted:
		outcome = "interrupted"
	case river.EventKindJobCancelled:
		outcome = "cancelled"
	default:
		return
	}
	kind := boundedJobLabel(event.Job.Kind, knownJobKinds)
	queue := boundedJobLabel(event.Job.Queue, knownJobQueues)
	m.total.WithLabelValues(kind, queue, outcome).Inc()
	if event.JobStats != nil {
		if event.JobStats.RunDuration >= 0 {
			m.run.WithLabelValues(kind, queue, outcome).Observe(event.JobStats.RunDuration.Seconds())
		}
		if event.JobStats.QueueWaitDuration >= 0 {
			m.wait.WithLabelValues(kind, queue, outcome).Observe(event.JobStats.QueueWaitDuration.Seconds())
		}
	}
}

// sample replaces the gauges of each measured part and keeps the last values of a failed one; the
// last-success timestamp tells the two apart.
func (m *jobMetrics) sample(snapshot maintenance.JobMetricsSnapshot, failed []string, now time.Time) {
	measured := func(part string) bool { return !slices.Contains(failed, part) }
	if measured(maintenance.SampleQueue) {
		m.available.Reset()
		for _, item := range snapshot.Available {
			m.available.WithLabelValues(boundedJobLabel(item.Kind, knownJobKinds), boundedJobLabel(item.Queue, knownJobQueues)).Add(float64(item.Count))
		}
		for _, queue := range knownJobQueues {
			m.oldestDue.WithLabelValues(queue).Set(0)
		}
		m.oldestDue.WithLabelValues("other").Set(0)
		for _, item := range snapshot.Due {
			queue := boundedJobLabel(item.Queue, knownJobQueues)
			m.oldestDue.WithLabelValues(queue).Set(max(0, now.Sub(item.ScheduledAt).Seconds()))
		}
	}
	if measured(maintenance.SampleSync) {
		m.oldestSuccess.Set(0)
		if snapshot.OldestSyncSuccess != nil {
			m.oldestSuccess.Set(float64(snapshot.OldestSyncSuccess.Unix()))
		}
		m.oldestAge.Set(0)
		if snapshot.OldestSyncAnchor != nil {
			m.oldestAge.Set(max(0, now.Sub(*snapshot.OldestSyncAnchor).Seconds()))
		}
		m.neverSynced.Set(float64(snapshot.NeverSynced))
	}
	if measured(maintenance.SampleIngestion) {
		m.checkpointAge.Set(0)
		if snapshot.OldestIngestCheckpoint != nil {
			m.checkpointAge.Set(max(0, now.Sub(*snapshot.OldestIngestCheckpoint).Seconds()))
		}
		m.stalled.Set(float64(snapshot.StalledIngestions))
	}
	if measured(maintenance.SampleIdleRuns) {
		m.idleRuns.Set(float64(snapshot.IdleRuns))
	}
	if measured(maintenance.SampleDirty) {
		m.sampleDirty(snapshot.DirtySources, now)
	}
}

func (m *jobMetrics) sampleDirty(dirty maintenance.DirtySourceBacklog, now time.Time) {
	var quarantined int64
	for _, reason := range maintenance.QuarantineReasons {
		m.quarantined.WithLabelValues(reason).Set(0)
	}
	m.quarantined.WithLabelValues("other").Set(0)
	for reason, count := range dirty.Quarantined {
		quarantined += count
		m.quarantined.WithLabelValues(boundedJobLabel(reason, maintenance.QuarantineReasons)).Add(float64(count))
	}
	m.dirty.WithLabelValues("pending").Set(float64(dirty.Pending))
	m.dirty.WithLabelValues("backoff").Set(float64(dirty.Backoff))
	m.dirty.WithLabelValues("quarantined").Set(float64(quarantined))
	for state, at := range map[string]*time.Time{"pending": dirty.OldestPending, "backoff": dirty.OldestBackoff} {
		m.dirtyAge.WithLabelValues(state).Set(0)
		if at != nil {
			m.dirtyAge.WithLabelValues(state).Set(max(0, now.Sub(*at).Seconds()))
		}
	}
}

// sampleErrorAttrs names a failed sample with a fixed class and the SQLSTATE; a database message can carry names and values.
func sampleErrorAttrs(err error) []any {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return []any{"error_class", "database_error", "sqlstate", pgErr.Code}
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return []any{"error_class", "timeout"}
	case errors.Is(err, context.Canceled):
		return []any{"error_class", "interrupted"}
	default:
		return []any{"error_class", "internal_error"}
	}
}
