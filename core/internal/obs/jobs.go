package obs

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
)

const jobSampleInterval = 15 * time.Second

var knownJobKinds = []string{
	(queue.ProcessWebhook{}).Kind(), (queue.SyncInstallation{}).Kind(),
	(queue.IngestContributions{}).Kind(), (queue.IngestIncremental{}).Kind(),
	(queue.IngestRepository{}).Kind(), (queue.ScoreProvisional{}).Kind(),
	(queue.SyncPeople{}).Kind(), (queue.ScoreOrganization{}).Kind(),
	(queue.CollectPublicReport{}).Kind(), (queue.AdministerOrganization{}).Kind(),
	(queue.Reconcile{}).Kind(), (queue.PurgeSessions{}).Kind(),
	(queue.PurgeWebhookDeliveries{}).Kind(),
}

var knownJobQueues = []string{river.QueueDefault, queue.GitHub, queue.RepositoryIngestion, queue.Scoring, queue.Administration, queue.Public}

type jobSubscriber interface {
	SubscribeConfig(*river.SubscribeConfig) (<-chan *river.Event, func())
}

type jobMetrics struct {
	total         *prometheus.CounterVec
	run           *prometheus.HistogramVec
	wait          *prometheus.HistogramVec
	available     *prometheus.GaugeVec
	oldestDue     *prometheus.GaugeVec
	oldestSuccess prometheus.Gauge
	oldestAge     prometheus.Gauge
	neverSynced   prometheus.Gauge
	checkpointAge prometheus.Gauge
	stalled       prometheus.Gauge
	collectors    []prometheus.Collector
}

func newJobMetrics(reg prometheus.Registerer) (*jobMetrics, error) {
	m := &jobMetrics{
		total: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gitorgasm_jobs_total", Help: "Job attempts observed by kind, queue, and outcome.",
		}, []string{"kind", "queue", "outcome"}),
		run: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "gitorgasm_job_run_duration_seconds", Help: "Time spent running a job attempt.",
			Buckets: []float64{.01, .1, .5, 1, 5, 15, 30, 60, 300, 900},
		}, []string{"kind", "queue", "outcome"}),
		wait: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "gitorgasm_job_queue_wait_duration_seconds", Help: "Time a job attempt spent available before execution.",
			Buckets: []float64{.01, .1, .5, 1, 5, 15, 30, 60, 300, 900},
		}, []string{"kind", "queue", "outcome"}),
		available: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "gitorgasm_jobs_available", Help: "Jobs currently in River's available state.",
		}, []string{"kind", "queue"}),
		oldestDue: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "gitorgasm_job_oldest_due_age_seconds", Help: "Age of the oldest runnable or overdue job by queue.",
		}, []string{"queue"}),
		oldestSuccess: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitorgasm_installation_sync_oldest_success_timestamp_seconds",
			Help: "Oldest metadata sync success among active installations; zero if none have succeeded.",
		}),
		oldestAge: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitorgasm_installation_sync_oldest_age_seconds",
			Help: "Largest active installation metadata sync age, measured from creation if never synced; zero if none.",
		}),
		neverSynced: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitorgasm_installations_never_synced", Help: "Active installations with no successful metadata sync.",
		}),
		checkpointAge: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitorgasm_ingestion_oldest_checkpoint_age_seconds",
			Help: "Maximum time without checkpoint progress across running ingestion attempts.",
		}),
		stalled: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitorgasm_ingestions_stalled",
			Help: "Active ingestion attempts without checkpoint progress for at least fifteen minutes.",
		}),
	}
	m.collectors = []prometheus.Collector{m.total, m.run, m.wait, m.available, m.oldestDue, m.oldestSuccess,
		m.oldestAge, m.neverSynced, m.checkpointAge, m.stalled}
	if err := reg.Register(m); err != nil {
		return nil, fmt.Errorf("register job metrics: %w", err)
	}
	return m, nil
}

func (m *jobMetrics) Describe(ch chan<- *prometheus.Desc) {
	for _, c := range m.collectors {
		c.Describe(ch)
	}
}

func (m *jobMetrics) Collect(ch chan<- prometheus.Metric) {
	for _, c := range m.collectors {
		c.Collect(ch)
	}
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
			if err == nil {
				now := time.Now()
				metrics.sample(snapshot, now)
				if snapshot.StalledIngestions == 0 {
					lastStallWarning = time.Time{}
				} else if now.Sub(lastStallWarning) >= 30*time.Minute {
					log.WarnContext(ctx, "ingestion checkpoints stopped advancing", "stalled_ingestions", snapshot.StalledIngestions)
					lastStallWarning = now
				}
			} else if ctx.Err() == nil {
				log.WarnContext(ctx, "job metrics sample failed", "error", err)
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

func (m *jobMetrics) sample(snapshot maintenance.JobMetricsSnapshot, now time.Time) {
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
	m.oldestSuccess.Set(0)
	if snapshot.OldestSyncSuccess != nil {
		m.oldestSuccess.Set(float64(snapshot.OldestSyncSuccess.Unix()))
	}
	m.oldestAge.Set(0)
	if snapshot.OldestSyncAnchor != nil {
		m.oldestAge.Set(max(0, now.Sub(*snapshot.OldestSyncAnchor).Seconds()))
	}
	m.neverSynced.Set(float64(snapshot.NeverSynced))
	m.checkpointAge.Set(0)
	if snapshot.OldestIngestCheckpoint != nil {
		m.checkpointAge.Set(max(0, now.Sub(*snapshot.OldestIngestCheckpoint).Seconds()))
	}
	m.stalled.Set(float64(snapshot.StalledIngestions))
}
