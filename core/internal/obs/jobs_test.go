package obs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	io_prometheus_client "github.com/prometheus/client_model/go"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/maintenance"
)

func metric(t *testing.T, reg *prometheus.Registry, name string, labels map[string]string) *io_prometheus_client.Metric {
	t.Helper()
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	for _, family := range families {
		if family.GetName() != name {
			continue
		}
		for _, item := range family.GetMetric() {
			if len(item.GetLabel()) != len(labels) {
				continue
			}
			match := true
			for _, label := range item.GetLabel() {
				if labels[label.GetName()] != label.GetValue() {
					match = false
				}
			}
			if match {
				return item
			}
		}
	}
	t.Fatalf("metric %s%v absent", name, labels)
	return nil
}

func TestJobMetricsEventOutcomesAndDurations(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		kind    river.EventKind
		state   rivertype.JobState
		outcome string
	}{
		{"completed", river.EventKindJobCompleted, rivertype.JobStateCompleted, "completed"},
		{"retryable", river.EventKindJobFailed, rivertype.JobStateRetryable, "retryable"},
		{"immediate retry", river.EventKindJobFailed, rivertype.JobStateAvailable, "retryable"},
		{"discarded", river.EventKindJobFailed, rivertype.JobStateDiscarded, "discarded"},
		{"snoozed available", river.EventKindJobSnoozed, rivertype.JobStateAvailable, "snoozed"},
		{"snoozed scheduled", river.EventKindJobSnoozed, rivertype.JobStateScheduled, "snoozed"},
		{"interrupted", river.EventKindJobInterrupted, rivertype.JobStateAvailable, "interrupted"},
		{"cancelled", river.EventKindJobCancelled, rivertype.JobStateCancelled, "cancelled"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			reg := prometheus.NewRegistry()
			m, err := newJobMetrics(reg)
			if err != nil {
				t.Fatal(err)
			}
			m.observe(&river.Event{Kind: test.kind,
				Job:      &rivertype.JobRow{Kind: (queue.SyncInstallation{}).Kind(), Queue: queue.GitHub, State: test.state},
				JobStats: &river.JobStatistics{RunDuration: 2500 * time.Millisecond, QueueWaitDuration: 1500 * time.Millisecond, CompleteDuration: 99 * time.Second},
			})
			labels := map[string]string{"kind": "sync_installation", "queue": queue.GitHub, "outcome": test.outcome}
			if got := metric(t, reg, "gitorgasm_jobs_total", labels).GetCounter().GetValue(); got != 1 {
				t.Fatalf("attempt count = %v", got)
			}
			for name, want := range map[string]float64{"gitorgasm_job_run_duration_seconds": 2.5, "gitorgasm_job_queue_wait_duration_seconds": 1.5} {
				hist := metric(t, reg, name, labels).GetHistogram()
				if hist.GetSampleCount() != 1 || hist.GetSampleSum() != want {
					t.Fatalf("%s count/sum = %d/%v", name, hist.GetSampleCount(), hist.GetSampleSum())
				}
			}
		})
	}
}

func TestJobMetricsBoundLabelsAndEmptySamples(t *testing.T) {
	t.Parallel()
	reg := prometheus.NewRegistry()
	m, err := newJobMetrics(reg)
	if err != nil {
		t.Fatal(err)
	}
	m.observe(nil)
	m.observe(&river.Event{Kind: river.EventKindQueuePaused})
	m.observe(&river.Event{Kind: river.EventKindJobCompleted, Job: &rivertype.JobRow{Kind: "private-tenant-123", Queue: "user-456"}})
	now := time.Unix(123456, 0)
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	m.sample(maintenance.JobMetricsSnapshot{Available: []maintenance.AvailableJobs{
		{Kind: "private-tenant-123", Queue: "user-456", Count: 2},
		{Kind: "another-secret", Queue: "another-queue", Count: 3},
	}, Due: []maintenance.DueQueue{
		{Queue: queue.GitHub, ScheduledAt: past},
		{Queue: "tenant-private-due-queue", ScheduledAt: past},
	}, OldestSyncSuccess: &past, OldestSyncAnchor: &past, NeverSynced: 2,
		OldestIngestCheckpoint: &past, StalledIngestions: 2, IdleRuns: 1}, nil, now)
	if got := metric(t, reg, "gitorgasm_jobs_available", map[string]string{"kind": "other", "queue": "other"}).GetGauge().GetValue(); got != 5 {
		t.Fatalf("unknown job aggregation = %v", got)
	}
	if got := metric(t, reg, "gitorgasm_installation_sync_oldest_age_seconds", nil).GetGauge().GetValue(); got != 3600 {
		t.Fatalf("sync age = %v", got)
	}
	if got := metric(t, reg, "gitorgasm_job_oldest_due_age_seconds", map[string]string{"queue": queue.GitHub}).GetGauge().GetValue(); got != 3600 {
		t.Fatalf("oldest due age = %v", got)
	}
	if got := metric(t, reg, "gitorgasm_ingestion_oldest_checkpoint_age_seconds", nil).GetGauge().GetValue(); got != 3600 {
		t.Fatalf("checkpoint age = %v", got)
	}
	if got := metric(t, reg, "gitorgasm_ingestions_stalled", nil).GetGauge().GetValue(); got != 2 {
		t.Fatalf("stalled ingestions = %v", got)
	}
	if got := metric(t, reg, "gitorgasm_ingestion_idle_runs", nil).GetGauge().GetValue(); got != 1 {
		t.Fatalf("idle runs = %v", got)
	}
	r := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, secret := range []string{"private-tenant", "user-456", "another-secret", "another-queue", "tenant-private-due-queue"} {
		if strings.Contains(r.Body.String(), secret) {
			t.Fatalf("unbounded label leaked: %s", secret)
		}
	}
	m.sample(maintenance.JobMetricsSnapshot{OldestSyncAnchor: &future}, nil, now)
	if got := metric(t, reg, "gitorgasm_installation_sync_oldest_age_seconds", nil).GetGauge().GetValue(); got != 0 {
		t.Fatalf("negative age = %v", got)
	}
	m.sample(maintenance.JobMetricsSnapshot{}, nil, now)
	if got := metric(t, reg, "gitorgasm_job_oldest_due_age_seconds", map[string]string{"queue": queue.GitHub}).GetGauge().GetValue(); got != 0 {
		t.Fatalf("empty sample retained oldest due age = %v", got)
	}
	for _, name := range []string{"gitorgasm_installation_sync_oldest_success_timestamp_seconds", "gitorgasm_installation_sync_oldest_age_seconds",
		"gitorgasm_installations_never_synced", "gitorgasm_ingestion_oldest_checkpoint_age_seconds", "gitorgasm_ingestions_stalled",
		"gitorgasm_ingestion_idle_runs"} {
		if got := metric(t, reg, name, nil).GetGauge().GetValue(); got != 0 {
			t.Fatalf("empty sample retained %s = %v", name, got)
		}
	}
	if _, err := newJobMetrics(reg); err == nil {
		t.Fatal("duplicate registration should return an error")
	}
}

func TestJobMetricsExportDirtyBacklogWithBoundedReasons(t *testing.T) {
	t.Parallel()
	reg := prometheus.NewRegistry()
	m, err := newJobMetrics(reg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_000_000, 0)
	first, retried := now.Add(-48*time.Hour), now.Add(-time.Hour)
	m.sample(maintenance.JobMetricsSnapshot{DirtySources: maintenance.DirtySourceBacklog{
		Pending: 3, Backoff: 2, OldestPending: &first, OldestBackoff: &retried,
		Quarantined: map[string]int64{"invalid_object": 1, "tenant-private-code": 4, "other": 1},
	}}, nil, now)
	for state, want := range map[string]float64{"pending": 3, "backoff": 2, "quarantined": 6} {
		if got := metric(t, reg, "gitorgasm_contribution_dirty_sources", map[string]string{"state": state}).GetGauge().GetValue(); got != want {
			t.Fatalf("%s sources = %v, want %v", state, got, want)
		}
	}
	for reason, want := range map[string]float64{"invalid_object": 1, "other": 5} {
		if got := metric(t, reg, "gitorgasm_contribution_dirty_quarantined_sources", map[string]string{"reason": reason}).GetGauge().GetValue(); got != want {
			t.Fatalf("%s quarantines = %v, want %v", reason, got, want)
		}
	}
	for state, want := range map[string]float64{"pending": 48 * 3600, "backoff": 3600} {
		if got := metric(t, reg, "gitorgasm_contribution_dirty_oldest_age_seconds", map[string]string{"state": state}).GetGauge().GetValue(); got != want {
			t.Fatalf("oldest %s age = %v, want %v", state, got, want)
		}
	}
	r := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if strings.Contains(r.Body.String(), "tenant-private-code") || strings.Contains(r.Body.String(), "github_invalid") {
		t.Fatal("unbounded or unused quarantine reason exported")
	}
	m.sample(maintenance.JobMetricsSnapshot{}, nil, now)
	if got := metric(t, reg, "gitorgasm_contribution_dirty_quarantined_sources", map[string]string{"reason": "invalid_object"}).GetGauge().GetValue(); got != 0 {
		t.Fatalf("empty sample retained quarantines = %v", got)
	}
	if got := metric(t, reg, "gitorgasm_contribution_dirty_oldest_age_seconds", map[string]string{"state": "pending"}).GetGauge().GetValue(); got != 0 {
		t.Fatalf("empty sample retained dirty age = %v", got)
	}
}

// A failed part keeps its last values while the other parts stay current.
func TestJobMetricsPartialSampleKeepsOnlyTheFailedPart(t *testing.T) {
	t.Parallel()
	reg := prometheus.NewRegistry()
	m, err := newJobMetrics(reg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_000_000, 0)
	first := now.Add(-time.Hour)
	m.sample(maintenance.JobMetricsSnapshot{NeverSynced: 2, StalledIngestions: 1,
		DirtySources: maintenance.DirtySourceBacklog{Pending: 4, OldestPending: &first}}, nil, now)
	m.sample(maintenance.JobMetricsSnapshot{NeverSynced: 5}, []string{maintenance.SampleDirty}, now)
	if got := metric(t, reg, "gitorgasm_installations_never_synced", nil).GetGauge().GetValue(); got != 5 {
		t.Fatalf("measured part = %v, want 5", got)
	}
	if got := metric(t, reg, "gitorgasm_ingestions_stalled", nil).GetGauge().GetValue(); got != 0 {
		t.Fatalf("measured stall = %v, want 0", got)
	}
	if got := metric(t, reg, "gitorgasm_contribution_dirty_sources", map[string]string{"state": "pending"}).GetGauge().GetValue(); got != 4 {
		t.Fatalf("failed part replaced with %v, want the last value 4", got)
	}
}

// The failure series of every kind exist before the first failure, so a first increase is visible.
func TestJobMetricsStartFailureSeriesAtZero(t *testing.T) {
	t.Parallel()
	reg := prometheus.NewRegistry()
	if _, err := newJobMetrics(reg); err != nil {
		t.Fatal(err)
	}
	for _, outcome := range []string{"retryable", "discarded"} {
		labels := map[string]string{"kind": (queue.IngestIncremental{}).Kind(), "queue": queue.GitHub, "outcome": outcome}
		if got := metric(t, reg, "gitorgasm_jobs_total", labels).GetCounter().GetValue(); got != 0 {
			t.Fatalf("%s = %v, want 0", outcome, got)
		}
	}
	metric(t, reg, "gitorgasm_jobs_total", map[string]string{"kind": (queue.Reconcile{}).Kind(), "queue": "default", "outcome": "discarded"})
}

type testSubscription struct {
	events chan *river.Event
	once   sync.Once
	closed bool
}

func (s *testSubscription) SubscribeConfig(_ *river.SubscribeConfig) (<-chan *river.Event, func()) {
	return s.events, func() {
		s.once.Do(func() { s.closed = true; close(s.events) })
	}
}

// After one healthy sample and then only failures, /metrics still answers 200 with the last values, but the
// last-success timestamp stops, so the stale-sampler rule fires without a made-up backlog.
func TestObserveJobsLastSuccessStopsWhenSamplesFail(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		reg := prometheus.NewRegistry()
		var calls atomic.Int64
		stop, err := observeJobs(ctx, &testSubscription{events: make(chan *river.Event)}, func(ctx context.Context) (maintenance.JobMetricsSnapshot, error) {
			if calls.Add(1) == 1 {
				return maintenance.JobMetricsSnapshot{}, nil
			}
			return maintenance.JobMetricsSnapshot{Failed: []string{maintenance.SampleDirty}}, errors.New("permission denied for table contribution_dirty_sources")
		}, slog.New(slog.DiscardHandler), reg)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		lastSuccess := func() float64 {
			return metric(t, reg, "gitorgasm_job_metrics_last_success_timestamp_seconds", nil).GetGauge().GetValue()
		}
		synctest.Wait()
		healthy := time.Now()
		if got := lastSuccess(); got != float64(healthy.Unix()) {
			t.Fatalf("last success = %v, want the healthy sample at %d", got, healthy.Unix())
		}
		time.Sleep(6 * time.Minute)
		synctest.Wait()
		if calls.Load() < 20 {
			t.Fatalf("samples = %d, want failures every %v", calls.Load(), jobSampleInterval)
		}
		r := httptest.NewRecorder()
		promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		if r.Code != http.StatusOK {
			t.Fatalf("metrics endpoint = %d", r.Code)
		}
		// The rule: time() - max(last_success) > 300.
		if stale := float64(time.Now().Unix()) - lastSuccess(); stale <= 300 {
			t.Fatalf("sample age = %vs, want the stale-sampler rule to fire", stale)
		}
		for _, state := range []string{"pending", "backoff", "quarantined"} {
			if got := metric(t, reg, "gitorgasm_contribution_dirty_sources", map[string]string{"state": state}).GetGauge().GetValue(); got != 0 {
				t.Fatalf("%s sources = %v, want no made-up backlog", state, got)
			}
		}
	})
}

func TestObserveJobsSamplingAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		sub := &testSubscription{events: make(chan *river.Event, 1)}
		reg := prometheus.NewRegistry()
		var calls atomic.Int64
		stop, err := observeJobs(ctx, sub, func(ctx context.Context) (maintenance.JobMetricsSnapshot, error) {
			call := calls.Add(1)
			if call == 3 {
				<-ctx.Done()
				return maintenance.JobMetricsSnapshot{}, ctx.Err()
			}
			if call == 2 {
				return maintenance.JobMetricsSnapshot{}, errors.New("database unavailable")
			}
			return maintenance.JobMetricsSnapshot{NeverSynced: 7}, nil
		}, slog.New(slog.DiscardHandler), reg)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("initial samples = %d", got)
		}
		time.Sleep(jobSampleInterval - time.Nanosecond)
		synctest.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("sample before boundary = %d", got)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if calls.Load() != 2 || metric(t, reg, "gitorgasm_installations_never_synced", nil).GetGauge().GetValue() != 7 {
			t.Fatal("failed sample changed last good metrics or cadence")
		}
		if got := metric(t, reg, "gitorgasm_job_metrics_last_success_timestamp_seconds", nil).GetGauge().GetValue(); got != float64(time.Now().Add(-jobSampleInterval).Unix()) {
			t.Fatalf("failed sample moved last success to %v", got)
		}
		time.Sleep(jobSampleInterval)
		synctest.Wait()
		if got := calls.Load(); got != 3 {
			t.Fatalf("third sample = %d", got)
		}
		sub.events <- &river.Event{Kind: river.EventKindJobCompleted, Job: &rivertype.JobRow{Kind: "sync_installation", Queue: queue.GitHub}}
		synctest.Wait()
		metric(t, reg, "gitorgasm_jobs_total", map[string]string{"kind": "sync_installation", "queue": queue.GitHub, "outcome": "completed"})
		cancel()
		stop()
		stop()
		if !sub.closed {
			t.Fatal("subscription remains live after stop")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if got := calls.Load(); got != 3 {
			t.Fatalf("sampler continued after stop: %d", got)
		}
	})
}

// A failed sample logs a fixed class and the SQLSTATE, never the database's message.
func TestObserveJobsLogsNoDatabaseText(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want []string
	}{
		{"database", &pgconn.PgError{Code: "42501", Message: "permission denied for table secret_name"}, []string{"error_class=database_error", "sqlstate=42501"}},
		{"timeout", fmt.Errorf("dirty sources: %w", context.DeadlineExceeded), []string{"error_class=timeout"}},
		{"other", errors.New("dial tcp 10.1.2.3:5432: connection refused"), []string{"error_class=internal_error"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var out bytes.Buffer
				var mu sync.Mutex
				log := slog.New(slog.NewTextHandler(&lockedWriter{w: &out, mu: &mu}, nil))
				stop, err := observeJobs(ctx, &testSubscription{events: make(chan *river.Event)}, func(context.Context) (maintenance.JobMetricsSnapshot, error) {
					return maintenance.JobMetricsSnapshot{Failed: []string{maintenance.SampleDirty}}, tc.err
				}, log, prometheus.NewRegistry())
				if err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				cancel()
				stop()
				mu.Lock()
				text := out.String()
				mu.Unlock()
				for _, want := range tc.want {
					if !strings.Contains(text, want) {
						t.Errorf("log %q lacks %q", text, want)
					}
				}
				for _, secret := range []string{"secret_name", "10.1.2.3", "permission denied", "connection refused"} {
					if strings.Contains(text, secret) {
						t.Errorf("log %q carries the raw error", text)
					}
				}
			})
		})
	}
}

type lockedWriter struct {
	w  *bytes.Buffer
	mu *sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
