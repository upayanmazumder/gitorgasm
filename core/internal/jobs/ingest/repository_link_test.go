package ingest

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// A Link header that cannot be read fails the repository with its own recorded code instead of deferring it
// every minute without one; this coordinator stops dispatching it and a later one resumes the checkpoint.
func TestRepositoryJobRecordsAnUnreadableLinkHeader(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	const coordinatorID = 500
	f.dispatch(t, coordinatorID)
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo/commits" {
			w.Header().Set("Link", `<http://example.invalid/next; rel="next"`)
		}
		_, _ = io.WriteString(w, `[]`)
	})
	worker := &RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}
	job := f.job(t, 30)
	if err := worker.Work(t.Context(), job); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `UPDATE river_job SET state = 'completed', finalized_at = now() WHERE id = $1`, job.ID)
	var blocked bool
	var code string
	err := f.owner.QueryRow(t.Context(), `SELECT rr.dispatch_failed_at IS NOT NULL, s.last_error FROM contribution_run_repositories rr
		JOIN scoring_state s ON s.installation_id = 11 WHERE rr.run_id = $1 AND rr.repository_id = 30`, f.run.ID).Scan(&blocked, &code)
	if err != nil || !blocked || code != "invalid_pagination" {
		t.Fatalf("unreadable Link header: blocked = %t, code = %q, err = %v", blocked, code, err)
	}
	f.exec(t, `UPDATE contribution_run_repositories SET dispatch_not_before = now() WHERE run_id = $1 AND repository_id = 30`, f.run.ID)
	if wait, incomplete := f.dispatch(t, coordinatorID); wait != 0 || !incomplete {
		t.Fatalf("same coordinator redispatched the failed repository: wait = %s, incomplete = %v", wait, incomplete)
	}
	if f.dispatch(t, coordinatorID+1); len(f.currentlyDispatched(t)) != 1 {
		t.Fatal("a later coordinator did not resume the failed repository")
	}
}
