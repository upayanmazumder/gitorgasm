package ingest

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// A slice reads by the stored name, which a new repository can take after a rename without any redirect. Its first
// request, repos/get, answers another repository's ID: nothing is read or staged, the published events stay, and the
// repository retries in this run with its reason instead of being skipped or quarantined.
func TestRepositorySliceWithAReusedNameDefersWithoutStaging(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	f.seedEvent(t, "30:issue_open:7007", "issue_open", "issue:7")
	var others atomic.Int32
	gh := repositoryTestGitHubServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/org/repo" {
			_, _ = io.WriteString(w, `{"id":31,"name":"repo","full_name":"org/repo"}`)
			return
		}
		others.Add(1)
		_, _ = io.WriteString(w, `[]`)
	})
	f.dispatch(t, 500)
	if err := (&RepositoryWorker{Pool: f.worker, GitHub: gh, Now: time.Now}).Work(t.Context(), f.job(t, 30)); err != nil {
		t.Fatal(err)
	}
	if n := others.Load(); n != 0 {
		t.Fatalf("requests after the reassigned repos/get = %d, want none", n)
	}
	if phase, blocked, deferred := f.repositoryState(t); phase != models.PhaseCommits || blocked || !deferred {
		t.Fatalf("reused name: phase = %q, blocked = %t, deferred = %t; want a retry from the same cursor", phase, blocked, deferred)
	}
	var staged int
	var code string
	if err := f.owner.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM staged_contributions WHERE run_id = $1),
		(SELECT COALESCE(last_error, '') FROM scoring_state WHERE installation_id = 11)`, f.run.ID).Scan(&staged, &code); err != nil {
		t.Fatal(err)
	}
	if staged != 0 || code != "repository_reassigned" {
		t.Fatalf("staged = %d, code = %q; want nothing staged and the reason recorded", staged, code)
	}
	if got := f.eventsOf(t, "issue:7"); got != 1 {
		t.Fatalf("issue:7 events = %d, want the published event kept", got)
	}
}

// A slice whose stored name still answers its ID costs exactly one extra request, and collects as before.
func TestRepositorySliceReadsItsRepositoryOnceAtTheStart(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	var reads atomic.Int32
	var first atomic.Value
	f.collectAndPublishWith(t, repositoryTestGitHubServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
		first.CompareAndSwap(nil, r.URL.Path)
		if r.URL.Path == "/repos/org/repo" {
			reads.Add(1)
			_, _ = io.WriteString(w, `{"id":30,"name":"repo","full_name":"org/repo"}`)
			return
		}
		_, _ = io.WriteString(w, `[]`)
	}))
	if n := reads.Load(); n != 1 || first.Load() != "/repos/org/repo" {
		t.Fatalf("repos/get reads = %d, first request = %v; want one read, before any other", n, first.Load())
	}
}
