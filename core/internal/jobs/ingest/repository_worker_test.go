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

	"github.com/jackc/pgx/v5/pgconn"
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
	// A status failure such as a 422 may be temporary: the cursor stays and the same coordinator retries it.
	var code, phase string
	err = f.owner.QueryRow(t.Context(), `SELECT s.last_error, rr.phase, rr.next_url, rr.dispatch_failed_at IS NOT NULL
		FROM scoring_state s JOIN contribution_run_repositories rr ON rr.run_id = $1 AND rr.repository_id = 30
		WHERE s.installation_id = 11`, f.run.ID).Scan(&code, &phase, &retained, &blocked)
	if err != nil || code != "github_invalid" || phase == "skipped" || retained != next || blocked {
		t.Fatalf("422 checkpoint: code = %q, phase = %q, next = %q, blocked = %t, err = %v", code, phase, retained, blocked, err)
	}
	if wait, incomplete := f.dispatch(t, coordinatorID); wait <= 0 || !incomplete {
		t.Fatalf("422 did not wait in this run: wait = %s, incomplete = %v", wait, incomplete)
	}
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now() WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	f.dispatch(t, coordinatorID)
	status.Store(http.StatusOK)
	if err := restarted.Work(t.Context(), f.job(t, 30)); err != nil {
		t.Fatal(err)
	}
	var restartedAt time.Time
	err = f.owner.QueryRow(t.Context(), `SELECT collection_started_at, phase FROM contribution_run_repositories
		WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&restartedAt, &phase)
	if err != nil || phase != models.PhaseDone || !restartedAt.Equal(started) {
		t.Fatalf("retried collection: phase = %q, started = %s (was %s), err = %v", phase, restartedAt, started, err)
	}
	if first, second := firstPageCalls.Load(), secondPageCalls.Load(); first != 1 || second != 4 {
		t.Fatalf("requests = first page %d, second page %d; want 1 and 4", first, second)
	}
}

// runOnce dispatches repository 30 to coordinatorID and runs its job once.
func (f repositoryFixture) runOnce(t *testing.T, gh *github.Client, coordinatorID int64) error {
	t.Helper()
	f.dispatch(t, coordinatorID)
	job := f.job(t, 30)
	err := (&RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}).Work(t.Context(), job)
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, job.ID)
	return err
}

// repositoryState reads repository 30's phase, whether its coordinator is blocked, and whether a retry is scheduled.
func (f repositoryFixture) repositoryState(t *testing.T) (phase string, blocked, deferred bool) {
	t.Helper()
	if err := f.owner.QueryRow(t.Context(), `SELECT phase, dispatch_failed_at IS NOT NULL, dispatch_not_before IS NOT NULL
		FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&phase, &blocked, &deferred); err != nil {
		t.Fatal(err)
	}
	return phase, blocked, deferred
}

// A status failure of this repository skips it only after failures repeat without progress for the failure
// window, counted from the first failure: an earlier wait, such as behind a rate limit, does not count.
func TestRepositoryStatusFailureSkipsOnlyAfterItRepeats(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	var calls atomic.Int32
	var firstPageOK atomic.Bool
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/repos/org/repo/commits" && r.URL.Query().Get("page") != "2" && firstPageOK.Load() {
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/repos/org/repo/commits?page=2>; rel="next"`, r.Host))
			_, _ = io.WriteString(w, `[]`)
			return
		}
		http.Error(w, `{"message":"Validation Failed"}`, http.StatusUnprocessableEntity)
	})
	// The repository waited for two hours without a checkpoint, then gets its first 422.
	f.dispatch(t, 500)
	f.exec(t, `UPDATE contribution_run_repositories SET collection_started_at = now() - interval '2 hours'
		WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	if err := f.runOnce(t, gh, 500); err != nil {
		t.Fatal(err)
	}
	if phase, blocked, deferred := f.repositoryState(t); phase == "skipped" || blocked || !deferred {
		t.Fatalf("first 422 after a long wait: phase = %q, blocked = %t, deferred = %t; want a retry in this run", phase, blocked, deferred)
	}
	if failing := f.failingFor(t); failing < 0 || failing > time.Minute {
		t.Fatalf("failure clock after the first 422 = %s; want it started now", failing)
	}
	// Cursor progress ends the run of failures: after a good first page, a 422 on the next starts a new clock.
	firstPageOK.Store(true)
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now(), failure_started_at = now() - interval '2 hours'
		WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	if err := f.runOnce(t, gh, 500); err != nil {
		t.Fatal(err)
	}
	if phase, _, deferred := f.repositoryState(t); phase == "skipped" || !deferred {
		t.Fatalf("422 after progress: phase = %q, deferred = %t; want a retry in this run", phase, deferred)
	}
	if failing := f.failingFor(t); failing < 0 || failing > time.Minute {
		t.Fatalf("failure clock after progress = %s; want it restarted", failing)
	}
	// Failures that keep repeating without progress for the window end the repository in this run.
	before := calls.Load()
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now(), failure_started_at = now() - interval '61 minutes'
		WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	if err := f.runOnce(t, gh, 500); err != nil {
		t.Fatal(err)
	}
	if phase, _, _ := f.repositoryState(t); phase != "skipped" || calls.Load() != before+1 {
		t.Fatalf("repeated 422: phase = %q, requests = %d", phase, calls.Load()-before)
	}
	if failing := f.failingFor(t); failing != -1 {
		t.Fatalf("failure clock after the skip = %s; want it cleared", failing)
	}
	if wait, incomplete := f.dispatch(t, 500); wait != 0 || incomplete {
		t.Fatalf("a skipped repository held the run: wait = %s, incomplete = %v", wait, incomplete)
	}
}

// failingFor reads how long repository 30's failure clock has run, or -1 when it is not running.
func (f repositoryFixture) failingFor(t *testing.T) time.Duration {
	t.Helper()
	var secs float64
	if err := f.owner.QueryRow(t.Context(), `SELECT COALESCE(EXTRACT(EPOCH FROM now() - failure_started_at)::double precision, -1)
		FROM contribution_run_repositories WHERE run_id = $1 AND repository_id = 30`, f.run.ID).Scan(&secs); err != nil {
		t.Fatal(err)
	}
	if secs == -1 {
		return -1
	}
	return time.Duration(secs * float64(time.Second))
}

// Failures of the installation's credentials are not the repository's: it keeps its cursor and waits for the
// next coordinator instead of being skipped, even after the failure window.
func TestInstallationFailuresNeverSkipTheRepository(t *testing.T) {
	for _, tc := range []struct {
		name   string
		token  http.HandlerFunc
		repo   http.HandlerFunc
		badKey bool
		code   string
	}{
		{name: "token mint 401", token: func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"A JSON web token could not be decoded"}`, http.StatusUnauthorized)
		}, code: "github_forbidden"},
		{name: "suspended installation 403", token: func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"This installation has been suspended"}`, http.StatusForbidden)
		}, code: "github_forbidden"},
		{name: "token mint 422", token: func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"Validation Failed"}`, http.StatusUnprocessableEntity)
		}, code: "github_invalid"},
		{name: "401 after the token refresh", repo: func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"Bad credentials"}`, http.StatusUnauthorized)
		}, code: "github_forbidden"},
		{name: "app key cannot sign", badKey: true, code: "internal_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
			repo := tc.repo
			if repo == nil {
				repo = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `[]`) }
			}
			gh := repositoryTestGitHubTokens(t, tc.token, repo)
			if tc.badKey {
				gh = github.New(&config.GitHub{AppID: 1, PrivateKey: &rsa.PrivateKey{}, APIBaseURL: "http://127.0.0.1:1", RequestTimeout: time.Second})
			}
			f.dispatch(t, 500)
			f.exec(t, `UPDATE contribution_run_repositories SET collection_started_at = now() - interval '2 hours',
				failure_started_at = now() - interval '2 hours' WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
			job := f.job(t, 30)
			if err := (&RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}).Work(t.Context(), job); err != nil {
				t.Fatal(err)
			}
			if phase, blocked, _ := f.repositoryState(t); phase == "skipped" || !blocked {
				t.Fatalf("phase = %q, blocked = %t; want the repository kept for the next coordinator", phase, blocked)
			}
			var code string
			if err := f.owner.QueryRow(t.Context(), `SELECT last_error FROM scoring_state WHERE installation_id = 11`).Scan(&code); err != nil || code != tc.code {
				t.Fatalf("last error = %q, %v; want %q", code, err, tc.code)
			}
		})
	}
}

// failingBudget fails to reserve or to settle an installation request in storage.
type failingBudget struct {
	reserve, observe error
}

func (b failingBudget) Reserve(context.Context, int64, github.RateResource) (int64, time.Duration, error) {
	return 1, 0, b.reserve
}

func (b failingBudget) Observe(context.Context, int64, github.RateResource, int64, github.BudgetObservation) error {
	return b.observe
}

// A failure of the request budget's storage is not the repository's, even when it looks like a data error
// or arrives together with a 404 on the repository's list.
func TestBudgetStorageFailuresNeverSkipTheRepository(t *testing.T) {
	constraint := &pgconn.PgError{Code: "23505", Message: "duplicate key"}
	for _, tc := range []struct {
		name   string
		budget failingBudget
		repo   http.HandlerFunc
	}{
		{name: "reserve constraint error", budget: failingBudget{reserve: constraint}},
		{name: "observe fails after a 404", budget: failingBudget{observe: constraint}, repo: func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
			repo := tc.repo
			if repo == nil {
				repo = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `[]`) }
			}
			gh := repositoryTestGitHub(t, repo)
			gh.SetInstallationRequestBudget(tc.budget)
			f.dispatch(t, 500)
			f.exec(t, `UPDATE contribution_run_repositories SET collection_started_at = now() - interval '2 hours',
				failure_started_at = now() - interval '2 hours' WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
			job := f.job(t, 30)
			if err := (&RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}).Work(t.Context(), job); err != nil {
				t.Fatal(err)
			}
			if phase, blocked, _ := f.repositoryState(t); phase == "skipped" || !blocked {
				t.Fatalf("phase = %q, blocked = %t; want the repository kept for the next coordinator", phase, blocked)
			}
			var code string
			if err := f.owner.QueryRow(t.Context(), `SELECT last_error FROM scoring_state WHERE installation_id = 11`).Scan(&code); err != nil || code != "internal_error" {
				t.Fatalf("last error = %q, %v; want internal_error", code, err)
			}
		})
	}
}

// GitHub answers List commits on an empty repository with a 409; the repository completes with no commits.
func TestEmptyRepositoryCompletesTheRepository(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	f.dispatch(t, 500)
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/commits" {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"message":"Git Repository is empty."}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	})
	job := f.job(t, 30)
	if err := (&RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}).Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if phase, blocked, deferred := f.repositoryState(t); phase != models.PhaseDone || blocked || deferred {
		t.Fatalf("empty repository: phase = %q, blocked = %t, deferred = %t; want done", phase, blocked, deferred)
	}
}

// A body that does not decode, such as a proxy page on a 200, is retried in the run and never skips the repository.
func TestUndecodableResponseRetriesTheRepository(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	f.dispatch(t, 500)
	f.exec(t, `UPDATE contribution_run_repositories SET collection_started_at = now() - interval '2 hours',
		failure_started_at = now() - interval '2 hours' WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `<html><body>gateway`)
	})
	job := f.job(t, 30)
	if err := (&RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}).Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	if phase, blocked, deferred := f.repositoryState(t); phase == "skipped" || blocked || !deferred {
		t.Fatalf("undecodable body: phase = %q, blocked = %t, deferred = %t; want a retry in this run", phase, blocked, deferred)
	}
}

func repositoryTestGitHub(t *testing.T, handler http.HandlerFunc) *github.Client {
	t.Helper()
	return repositoryTestGitHubTokens(t, nil, handler)
}

// repositoryTestGitHubTokens serves installation tokens with token, or a valid token when token is nil. repos/get
// of the fixtures' org/repo answers its ID, 30, as every slice reads it first.
func repositoryTestGitHubTokens(t *testing.T, token, handler http.HandlerFunc) *github.Client {
	t.Helper()
	return repositoryTestGitHubServer(t, token, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo" {
			_, _ = io.WriteString(w, `{"id":30,"name":"repo","full_name":"org/repo"}`)
			return
		}
		handler(w, r)
	})
}

// repositoryTestGitHubServer serves every request but the installation token with handler, repos/get included.
func repositoryTestGitHubServer(t *testing.T, token, handler http.HandlerFunc) *github.Client {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/app/installations/11/access_tokens" {
			if token != nil {
				token(w, r)
				return
			}
			_, _ = fmt.Fprintf(w, `{"token":"test-token","expires_at":%q}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
			return
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return github.New(&config.GitHub{AppID: 1, PrivateKey: key, APIBaseURL: srv.URL, RequestTimeout: 3 * time.Second})
}
