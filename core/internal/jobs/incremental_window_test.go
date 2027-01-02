package jobs_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/incremental"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// An issue created upstream a few seconds ahead of the worker's clock is neither published empty nor
// acknowledged; a wake is queued, and the later drain publishes it once.
func TestIncrementalDrainWaitsForAHintAheadOfTheWorkerClock(t *testing.T) {
	fx := newFailureFixture(t)
	clock := time.Now().UTC().Truncate(time.Second)
	created := clock.Add(5 * time.Second)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, created))
	}
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", created, false, false); err != nil {
		t.Fatal(err)
	}
	drain := func(now time.Time) error {
		w := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: func() time.Time { return now }}
		return w.Work(t.Context(), &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}})
	}
	if err := drain(clock); err != nil {
		t.Fatalf("first drain: %v", err)
	}
	if fx.published(t, "issue:5") || fx.state(t, "issue:5") == nil || fx.issue5Gets.Load() != 0 {
		t.Fatalf("a hint ahead of the window was collected or acknowledged (reads %d)", fx.issue5Gets.Load())
	}
	if wakes := fx.queuedWakes(t); len(wakes) != 1 || time.Until(wakes[0]) < 4*time.Second {
		t.Fatalf("wakes = %v, want one about six seconds ahead", wakes)
	}
	if err := drain(clock.Add(10 * time.Second)); err != nil {
		t.Fatalf("later drain: %v", err)
	}
	var events int
	if err := fx.pool.QueryRow(t.Context(), `SELECT count(*) FROM contribution_events WHERE installation_id = $1 AND source_scope = 'issue:5' AND kind = 'issue_open'`, instID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 || fx.state(t, "issue:5") != nil || fx.issue5Gets.Load() != 1 {
		t.Fatalf("later drain: events=%d state=%+v reads=%d; want one published, acknowledged source", events, fx.state(t, "issue:5"), fx.issue5Gets.Load())
	}
}

// A delivery whose object claims an update far in the future waits at most the hint bound, not until that date;
// a hint an earlier release stored uncapped is collected at once and logged once.
func TestIncrementalDrainDoesNotWaitForAFarFutureHint(t *testing.T) {
	fx := newFailureFixture(t)
	clock := time.Now().UTC().Truncate(time.Second)
	fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, issueJSON(5005, 5, clock.Add(-time.Hour)))
	}
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", clock.AddDate(80, 0, 0), false, false); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	drain := func(now time.Time) error {
		w := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: func() time.Time { return now }, Log: slog.New(slog.NewTextHandler(&logs, nil))}
		return w.Work(t.Context(), &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}})
	}
	if err := drain(clock); err != nil {
		t.Fatalf("first drain: %v", err)
	}
	if wakes := fx.queuedWakes(t); len(wakes) != 1 || time.Until(wakes[0]) > contributions.MaxHintLead+time.Minute {
		t.Fatalf("wakes = %v, want one within the hint bound", wakes)
	}
	if err := drain(clock.Add(contributions.MaxHintLead + time.Minute)); err != nil {
		t.Fatalf("later drain: %v", err)
	}
	if !fx.published(t, "issue:5") || fx.state(t, "issue:5") != nil {
		t.Fatalf("capped hint: published=%t state=%+v; want the source collected and acknowledged", fx.published(t, "issue:5"), fx.state(t, "issue:5"))
	}
	// An earlier release stored the hint as sent.
	if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", clock, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.pool.Exec(t.Context(), `UPDATE contribution_dirty_sources SET event_time = now() + interval '80 years' WHERE source_scope = 'issue:5'`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := drain(clock); err != nil {
			t.Fatalf("drain: %v", err)
		}
	}
	if fx.state(t, "issue:5") != nil || fx.issue5Gets.Load() != 2 {
		t.Fatalf("stored far hint: state=%+v reads=%d; want it collected at once", fx.state(t, "issue:5"), fx.issue5Gets.Load())
	}
	if n := strings.Count(logs.String(), "far ahead of the worker clock"); n != 1 {
		t.Fatalf("skew logged %d times, want once:\n%s", n, logs.String())
	}
}

// A hint that falls due between the drain's last claim and its wake lookup is either collected or woken, since
// the lookup counts hints from the claim's window end. The clock moves one second on each read, and the hint is
// placed at each second in turn, so one of them lands between the two reads.
func TestIncrementalDrainWakesForAHintDueAfterItsLastClaim(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second)
	for offset := range 16 {
		fx := newFailureFixture(t)
		hint := base.Add(time.Duration(offset) * time.Second)
		fx.issue5 = func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprint(w, issueJSON(5005, 5, hint))
		}
		if err := contributions.MarkDirtySource(t.Context(), fx.pool, instID, apiRepoID, "issue:5", hint, false, false); err != nil {
			t.Fatal(err)
		}
		var reads atomic.Int64
		clock := func() time.Time { return base.Add(time.Duration(reads.Add(1)-1) * time.Second) }
		w := &incremental.Worker{Pool: fx.worker, GitHub: fx.gh, Now: clock}
		if err := w.Work(t.Context(), &river.Job[queue.IngestIncremental]{Args: queue.IngestIncremental{InstallationID: instID}}); err != nil {
			t.Fatalf("offset %d: drain: %v", offset, err)
		}
		if fx.issue5Gets.Load() == 0 && len(fx.queuedWakes(t)) == 0 {
			t.Fatalf("offset %d: the hint was neither collected nor woken", offset)
		}
	}
}
