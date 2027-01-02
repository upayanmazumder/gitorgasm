package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/obs"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A canceled job writes one warning with a fixed code, the kind and the ID, and no attempt record. A worker that
// already logged the reason writes no second line.
func TestCanceledJobsLogOneFixedLine(t *testing.T) {
	pool := testdb.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	capture := &captureHandler{}
	workers := river.NewWorkers()
	river.AddWorker(workers, river.WorkFunc(func(context.Context, *river.Job[queue.SyncInstallation]) error {
		return execution.RetryDecision(fmt.Errorf("sync: %w", &github.APIError{Operation: "repos/get", Status: 403, Kind: github.KindForbidden, Message: responseText}))
	}))
	river.AddWorker(workers, river.WorkFunc(func(context.Context, *river.Job[queue.PurgeSessions]) error {
		return execution.LoggedCancel(fmt.Errorf("purge: %s", responseText))
	}))
	errs, middleware := jobLogging(slog.New(capture))
	client, err := river.NewClient(riverpgxv5.New(testdb.Worker(t, pool)), &river.Config{
		Workers: workers, Logger: slog.New(obs.QuietRiverHandler(capture)), ErrorHandler: errs, Middleware: middleware,
		Queues: map[string]river.QueueConfig{queue.GitHub: {MaxWorkers: 1}, river.QueueDefault: {MaxWorkers: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	events, unsubscribe := client.Subscribe(river.EventKindJobCancelled)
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
	sync, err := client.Insert(ctx, queue.SyncInstallation{InstallationID: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	purge, err := client.Insert(ctx, queue.PurgeSessions{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var canceled []int64
	for len(canceled) < 2 {
		select {
		case event := <-events:
			canceled = append(canceled, event.Job.ID)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if !slices.Contains(canceled, sync.Job.ID) || !slices.Contains(canceled, purge.Job.ID) {
		t.Fatalf("canceled jobs = %v, want %d and %d", canceled, sync.Job.ID, purge.Job.ID)
	}
	var lines []capturedRecord
	for _, rec := range capture.snapshot() {
		for _, value := range rec.attrs {
			if strings.Contains(value, responseText) {
				t.Fatalf("raw error text logged: %q %v", rec.msg, rec.attrs)
			}
		}
		if strings.HasPrefix(rec.msg, "job ") {
			lines = append(lines, rec)
		}
	}
	if len(lines) != 1 {
		t.Fatalf("job records = %+v, want one cancel line", lines)
	}
	rec := lines[0]
	if rec.level != slog.LevelWarn || rec.msg != "job canceled" || rec.attrs["job_kind"] != "sync_installation" ||
		rec.attrs["job_id"] != fmt.Sprint(sync.Job.ID) || rec.attrs["error_code"] != "github_forbidden" {
		t.Fatalf("cancel record = %+v, want a warning with the fixed code, kind and ID", rec)
	}
}

func TestWorkerClientLogsCanceledJobs(t *testing.T) {
	t.Parallel()
	errs, middleware := jobLogging(slog.New(&captureHandler{}))
	if errs == nil || len(middleware) != 1 {
		t.Fatalf("job logging = %v, %v; want the error handler and the cancel middleware", errs, middleware)
	}
	if errs, middleware := jobLogging(nil); errs != nil || middleware != nil {
		t.Fatal("job logging without a logger must install nothing")
	}
}
