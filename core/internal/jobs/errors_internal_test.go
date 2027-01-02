package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

type capturedRecord struct {
	level slog.Level
	msg   string
	attrs map[string]string
}

type captureHandler struct {
	mu      sync.Mutex
	records []capturedRecord
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	rec := capturedRecord{level: r.Level, msg: r.Message, attrs: map[string]string{}}
	r.Attrs(func(a slog.Attr) bool {
		rec.attrs[a.Key] = a.Value.String()
		return true
	})
	h.mu.Lock()
	h.records = append(h.records, rec)
	h.mu.Unlock()
	return nil
}

func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

func (h *captureHandler) snapshot() []capturedRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]capturedRecord(nil), h.records...)
}

type immediateRetry struct{}

func (immediateRetry) NextRetry(*rivertype.JobRow) time.Time { return time.Now() }

const responseText = "response body text that must not reach the log"

// A real River client logs each failed attempt once, with a fixed code, the kind and the ID: a warning while
// attempts remain and an error on the last one. River's own record with the raw error text is dropped.
func TestFailedAttemptsLogFixedCodesOnly(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	capture := &captureHandler{}
	workers := river.NewWorkers()
	river.AddWorker(workers, river.WorkFunc(func(context.Context, *river.Job[queue.SyncInstallation]) error {
		return fmt.Errorf("sync: %w", &github.APIError{Operation: "repos/get", Status: 422, Kind: github.KindInvalid, Message: responseText})
	}))
	client, err := river.NewClient(riverpgxv5.New(testdb.Worker(t, pool)), &river.Config{
		Workers: workers, Logger: slog.New(obs.QuietRiverHandler(capture)), ErrorHandler: errorHandler{log: slog.New(capture)},
		RetryPolicy: immediateRetry{}, Queues: map[string]river.QueueConfig{queue.GitHub: {MaxWorkers: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events, unsubscribe := client.Subscribe(river.EventKindJobFailed)
	defer unsubscribe()
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stopCtx, stopCancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
		defer stopCancel()
		if err := client.Stop(stopCtx); err != nil {
			t.Errorf("stop River: %v", err)
		}
	})
	inserted, err := client.Insert(ctx, queue.SyncInstallation{InstallationID: 1}, &river.InsertOpts{MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	for failures := 0; failures < 2; {
		select {
		case event := <-events:
			if event.Job.ID == inserted.Job.ID {
				failures++
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	var attempts []capturedRecord
	for _, rec := range capture.snapshot() {
		for _, value := range rec.attrs {
			if strings.Contains(value, responseText) {
				t.Fatalf("raw error text logged: %q %v", rec.msg, rec.attrs)
			}
		}
		if strings.HasPrefix(rec.msg, "job attempt failed") {
			attempts = append(attempts, rec)
		}
	}
	if len(attempts) != 2 {
		t.Fatalf("attempt records = %+v, want two", attempts)
	}
	id := fmt.Sprint(inserted.Job.ID)
	for i, want := range []struct {
		level slog.Level
		msg   string
	}{{slog.LevelWarn, "job attempt failed"}, {slog.LevelError, "job attempt failed; no attempts left"}} {
		rec := attempts[i]
		if rec.level != want.level || rec.msg != want.msg || rec.attrs["job_kind"] != "sync_installation" || rec.attrs["job_id"] != id ||
			rec.attrs["attempt"] != fmt.Sprint(i+1) || rec.attrs["error_code"] != "github_invalid" ||
			rec.attrs["github_operation"] != "repos/get" || rec.attrs["github_status"] != "422" {
			t.Fatalf("attempt %d record = %+v, want %+v with fixed fields", i+1, rec, want)
		}
	}
}

func TestFailureCodesAreFixed(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err  error
		want string
	}{
		{&github.CredentialError{Err: errors.New(responseText)}, "github_credential"},
		{&github.BudgetError{Err: errors.New(responseText)}, "github_budget"},
		{&github.APIError{Kind: github.KindNotFound, Message: responseText}, "github_not_found"},
		{&github.APIError{Kind: github.KindTransient, Message: responseText}, "github_unavailable"},
		{fmt.Errorf("wrapped: %w", context.DeadlineExceeded), "timeout"},
		{errors.New(responseText), "internal_error"},
	} {
		if got := failureCode(test.err); got != test.want {
			t.Errorf("failureCode(%T) = %q, want %q", test.err, got, test.want)
		}
	}
}

// A rescuer pass that discarded jobs is raised to a warning; routine River chatter stays dropped.
func TestQuietRiverHandlerRaisesRescuerDiscards(t *testing.T) {
	t.Parallel()
	capture := &captureHandler{}
	log := slog.New(obs.QuietRiverHandler(capture))
	log.Info("maintenance.JobRescuer: Ran successfully", "num_jobs_discarded", int64(2), "num_jobs_retry_scheduled", int64(0))
	log.Info("maintenance.JobRescuer: Ran successfully", "num_jobs_discarded", int64(0), "num_jobs_retry_scheduled", int64(3))
	log.Info("producer: Fetched jobs")
	log.Info("jobexecutor.JobExecutor: Job errored; retrying", "error", responseText)
	log.Warn("jobexecutor.JobExecutor: job cancelled remotely")
	got := capture.snapshot()
	if len(got) != 2 || got[0].level != slog.LevelWarn || got[0].attrs["num_jobs_discarded"] != "2" ||
		got[1].msg != "jobexecutor.JobExecutor: job cancelled remotely" {
		t.Fatalf("records = %+v, want the raised rescuer discard and the warning", got)
	}
}
