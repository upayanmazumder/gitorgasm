package ingest

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/config"
	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
)

func TestRepositoryJobResumesCheckpointAcrossRescueAndFailures(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	const coordinatorID = 500
	f.dispatch(t, coordinatorID)
	job := f.job(t, 30)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	var firstPageCalls, secondPageCalls atomic.Int32
	var status atomic.Int32
	status.Store(http.StatusForbidden)
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/commits" {
			if r.URL.Query().Get("page") != "2" {
				firstPageCalls.Add(1)
				select {
				case entered <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
				w.Header().Set("Link", fmt.Sprintf(`<http://%s/repos/org/repo/commits?page=2>; rel="next"`, r.Host))
			} else {
				secondPageCalls.Add(1)
				switch status.Load() {
				case http.StatusForbidden:
					w.Header().Set("X-RateLimit-Remaining", "0")
					w.Header().Set("Retry-After", "60")
					http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
					return
				case http.StatusBadGateway:
					http.Error(w, `{"message":"private upstream diagnostic"}`, http.StatusBadGateway)
					return
				case http.StatusUnprocessableEntity:
					http.Error(w, `{"message":"private upstream diagnostic"}`, http.StatusUnprocessableEntity)
					return
				}
			}
		}
		_, _ = io.WriteString(w, `[]`)
	})
	worker := &RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { finished <- worker.Work(ctx, job) }()
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	select {
	case <-entered:
	case err := <-finished:
		t.Fatalf("repo job exited before collecting: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var snooze *river.JobSnoozeError
	if err := execution.WithSessionLock(ctx, f.worker, LockKey, 11, func(*pgxpool.Conn) error {
		t.Error("legacy installation ingestion overlapped an active repository job")
		return nil
	}); !errors.As(err, &snooze) {
		t.Errorf("legacy installation job = %v, want contention snooze", err)
	}
	if err := worker.Work(ctx, job); !errors.As(err, &snooze) {
		t.Errorf("duplicate rescued job = %v, want contention snooze", err)
	}
	close(release)
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, job.ID)
	var started time.Time
	var next string
	err := f.owner.QueryRow(t.Context(), `SELECT collection_started_at, next_url FROM contribution_run_repositories
		WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&started, &next)
	if err != nil || next == "" {
		t.Fatalf("rate limited collection lost its page: %q, %v", next, err)
	}
	if wait, _ := f.dispatch(t, coordinatorID); wait <= 0 || len(f.currentlyDispatched(t)) != 0 {
		t.Fatalf("rate limit delay not retained: wait = %s", wait)
	}
	// Move only the persisted deadline, rather than waiting a minute.
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now() WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	f.dispatch(t, coordinatorID)
	status.Store(http.StatusBadGateway)
	job = f.job(t, 30)
	restarted := &RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}
	if err := restarted.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, job.ID)
	// A transient failure keeps the checkpoint and the same coordinator retries it after the cooldown.
	var blocked bool
	var retained string
	err = f.owner.QueryRow(t.Context(), `SELECT dispatch_failed_at IS NOT NULL, next_url FROM contribution_run_repositories
		WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&blocked, &retained)
	if err != nil || blocked || retained != next {
		t.Fatalf("transient checkpoint: blocked = %t, next = %q, err = %v", blocked, retained, err)
	}
	if wait, incomplete := f.dispatch(t, coordinatorID); wait <= 0 || !incomplete {
		t.Fatalf("transient failure did not wait in this run: wait = %s, incomplete = %v", wait, incomplete)
	}
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now() WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	f.dispatch(t, coordinatorID)
	status.Store(http.StatusUnprocessableEntity)
	job = f.job(t, 30)
	if err := restarted.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, job.ID)
	var code string
	err = f.owner.QueryRow(t.Context(), `SELECT s.last_error, rr.next_url FROM scoring_state s
		JOIN contribution_run_repositories rr ON rr.run_id = $1 AND rr.repository_id = 30
		WHERE s.installation_id = 11`, f.run.ID).Scan(&code, &retained)
	if err != nil || code != "github_invalid" || retained != next {
		t.Fatalf("failed checkpoint: code = %q, next = %q, err = %v", code, retained, err)
	}
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now() WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	if wait, incomplete := f.dispatch(t, coordinatorID); wait != 0 || !incomplete {
		t.Fatalf("same coordinator resumed failed repository: wait = %s, incomplete = %v", wait, incomplete)
	}
	f.dispatch(t, coordinatorID+1)
	status.Store(http.StatusOK)
	if err := restarted.Work(t.Context(), f.job(t, 30)); err != nil {
		t.Fatal(err)
	}
	var restartedAt time.Time
	var phase string
	err = f.owner.QueryRow(t.Context(), `SELECT collection_started_at, phase FROM contribution_run_repositories
		WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&restartedAt, &phase)
	if err != nil || phase != models.PhaseDone || !restartedAt.Equal(started) {
		t.Fatalf("restarted collection: phase = %q, started = %s (was %s), err = %v", phase, restartedAt, started, err)
	}
	if first, second := firstPageCalls.Load(), secondPageCalls.Load(); first != 1 || second != 4 {
		t.Fatalf("requests = first page %d, second page %d; want 1 and 4", first, second)
	}
}

func repositoryTestGitHub(t *testing.T, handler http.HandlerFunc) *github.Client {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/installations/11/access_tokens" {
			_, _ = fmt.Fprintf(w, `{"token":"test-token","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return github.New(&config.GitHub{AppID: 1, PrivateKey: key, APIBaseURL: srv.URL, RequestTimeout: 3 * time.Second})
}
