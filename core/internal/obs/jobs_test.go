package obs

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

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
		OldestIngestCheckpoint: &past, StalledIngestions: 2}, now)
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
	r := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	for _, secret := range []string{"private-tenant", "user-456", "another-secret", "another-queue", "tenant-private-due-queue"} {
		if strings.Contains(r.Body.String(), secret) {
			t.Fatalf("unbounded label leaked: %s", secret)
		}
	}
	m.sample(maintenance.JobMetricsSnapshot{OldestSyncAnchor: &future}, now)
	if got := metric(t, reg, "gitorgasm_installation_sync_oldest_age_seconds", nil).GetGauge().GetValue(); got != 0 {
		t.Fatalf("negative age = %v", got)
	}
	m.sample(maintenance.JobMetricsSnapshot{}, now)
	if got := metric(t, reg, "gitorgasm_job_oldest_due_age_seconds", map[string]string{"queue": queue.GitHub}).GetGauge().GetValue(); got != 0 {
		t.Fatalf("empty sample retained oldest due age = %v", got)
	}
	for _, name := range []string{"gitorgasm_installation_sync_oldest_success_timestamp_seconds", "gitorgasm_installation_sync_oldest_age_seconds",
		"gitorgasm_installations_never_synced", "gitorgasm_ingestion_oldest_checkpoint_age_seconds", "gitorgasm_ingestions_stalled"} {
		if got := metric(t, reg, name, nil).GetGauge().GetValue(); got != 0 {
			t.Fatalf("empty sample retained %s = %v", name, got)
		}
	}
	if _, err := newJobMetrics(reg); err == nil {
		t.Fatal("duplicate registration should return an error")
	}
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
