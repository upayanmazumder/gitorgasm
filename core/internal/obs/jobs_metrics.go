package obs

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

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
	idleRuns      prometheus.Gauge
	lastSuccess   prometheus.Gauge
	dirty         *prometheus.GaugeVec
	quarantined   *prometheus.GaugeVec
	dirtyAge      *prometheus.GaugeVec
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
			Help: "Running ingestion attempts without checkpoint progress for fifteen minutes.",
		}),
		idleRuns: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitorgasm_ingestion_idle_runs",
			Help: "Open ingestion runs without progress for six hours while no ingestion job of their installation is running.",
		}),
		lastSuccess: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "gitorgasm_job_metrics_last_success_timestamp_seconds",
			Help: "Time of the last job metrics sample in which every query succeeded; zero until the first one.",
		}),
		dirty: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "gitorgasm_contribution_dirty_sources", Help: "Dirty contribution sources of active installations by state: pending, backoff or quarantined.",
		}, []string{"state"}),
		quarantined: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "gitorgasm_contribution_dirty_quarantined_sources", Help: "Quarantined dirty contribution sources by failure reason.",
		}, []string{"reason"}),
		dirtyAge: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "gitorgasm_contribution_dirty_oldest_age_seconds",
			Help: "Time since the first request of the oldest dirty source by state: pending or backoff; zero if none.",
		}, []string{"state"}),
	}
	m.collectors = []prometheus.Collector{m.total, m.run, m.wait, m.available, m.oldestDue, m.oldestSuccess,
		m.oldestAge, m.neverSynced, m.checkpointAge, m.stalled, m.idleRuns, m.lastSuccess, m.dirty, m.quarantined, m.dirtyAge}
	// Failure series exist from the start, so the first failure after a restart is an increase.
	for _, job := range knownJobs {
		for _, outcome := range []string{"retryable", "discarded"} {
			m.total.WithLabelValues(job.Kind(), boundedJobLabel(jobQueue(job), knownJobQueues), outcome)
		}
	}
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
