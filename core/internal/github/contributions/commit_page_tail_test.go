package contributions

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

var errSliceSpent = errors.New("slice spent")

// tailPages serves 120 commits on two list pages: 100, then 20. One commit has no GraphQL answer and one
// continues its association list, so both also use REST.
type tailPages struct {
	shas             []string
	queried          map[string]int
	rest             map[string]int
	mu               sync.Mutex
	unanswered, more string
}

func newTailPages() *tailPages {
	p := &tailPages{queried: map[string]int{}, rest: map[string]int{}}
	for i := range 120 {
		p.shas = append(p.shas, fmt.Sprintf("%040x", i+1))
	}
	p.unanswered, p.more = p.shas[40], p.shas[60]
	return p
}

func (p *tailPages) client(t *testing.T) *github.Client {
	t.Helper()
	commits := make([]string, len(p.shas))
	for i, sha := range p.shas {
		commits[i] = commitJSON(sha, "2026-10-26T01:00:00Z")
	}
	facts := map[string]string{}
	for i, sha := range p.shas {
		switch {
		case sha == p.unanswered:
		case sha == p.more:
			facts[sha] = commitFactsJSON(sha, i, 1, true)
		case i%7 == 0:
			facts[sha] = commitFactsJSON(sha, i, 1, false, mergedNode)
		default:
			facts[sha] = commitFactsJSON(sha, i, 1, false)
		}
	}
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/org/repo/commits":
			if r.URL.Query().Get("page") == "2" {
				_, _ = fmt.Fprint(w, "["+strings.Join(commits[100:], ",")+"]")
				return
			}
			w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=2>; rel="next"`, r.Host, r.URL.Path))
			_, _ = fmt.Fprint(w, "["+strings.Join(commits[:100], ",")+"]")
		case r.URL.Path == "/graphql":
			requested := commitFactsRequest(t, r)
			p.mu.Lock()
			for _, sha := range requested {
				p.queried[sha]++
			}
			p.mu.Unlock()
			_, _ = fmt.Fprint(w, commitFactsResponse(requested, facts))
		case strings.HasPrefix(r.URL.Path, "/repos/org/repo/commits/"):
			rest := strings.TrimPrefix(r.URL.Path, "/repos/org/repo/commits/")
			p.mu.Lock()
			p.rest[rest]++
			p.mu.Unlock()
			if strings.HasSuffix(rest, "/pulls") {
				_, _ = fmt.Fprint(w, "[]")
			} else {
				_, _ = fmt.Fprintf(w, `{"sha":%q,"stats":{"additions":7,"deletions":1}}`, rest)
			}
		default:
			emptyPhase(t, w, r)
		}
	})
	return c
}

func (p *tailPages) counts() (map[string]int, map[string]int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return maps.Clone(p.queried), maps.Clone(p.rest)
}

// collectInSlices ends a slice after every checkpoints, as the repository worker yields at a durable
// boundary, and resumes from the last staged cursor until the pass finishes. A zero every never yields.
// Each observe function sees every checkpoint.
func collectInSlices(t *testing.T, c *github.Client, recorder *commitRecorder, every int, observe ...func(models.ContributionPage)) int {
	t.Helper()
	slices := 0
	for {
		slices++
		checkpoints := 0
		err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), recorder.cursor, Options{}, func(page models.ContributionPage) error {
			if recorder.events == nil {
				recorder.events = map[string]models.Contribution{}
			}
			for _, event := range page.Events {
				recorder.events[event.EventID] = event
			}
			recorder.details = append(recorder.details, page.CommitDetails...)
			recorder.cursor = page.Next
			for _, f := range observe {
				f(page)
			}
			checkpoints++
			if every > 0 && checkpoints >= every && page.Next.Phase != models.PhaseDone {
				return errSliceSpent
			}
			return nil
		})
		if err == nil {
			return slices
		}
		if !errors.Is(err, errSliceSpent) {
			t.Fatalf("slice %d: %v", slices, err)
		}
		if slices > 1000 {
			t.Fatal("the pass does not finish")
		}
	}
}

func unsplitTailRun(t *testing.T) *commitRecorder {
	t.Helper()
	var recorder commitRecorder
	collectInSlices(t, newTailPages().client(t), &recorder, 0)
	if len(recorder.events) != 120 || recorder.cursor.Phase != models.PhaseDone {
		t.Fatalf("unsplit run: %d events, cursor %+v", len(recorder.events), recorder.cursor)
	}
	return &recorder
}

func requireSameTailResults(t *testing.T, got, want *commitRecorder) {
	t.Helper()
	if !reflect.DeepEqual(got.events, want.events) {
		t.Errorf("events differ from an unsplit run: %d events, want %d", len(got.events), len(want.events))
	}
	if !reflect.DeepEqual(got.details, want.details) {
		t.Errorf("commit details differ from an unsplit run: %d, want %d", len(got.details), len(want.details))
	}
}

func TestCollectCommitFactsQueriesEachCommitOnceAcrossSlices(t *testing.T) {
	want := unsplitTailRun(t)
	for _, every := range []int{1, 7, 33} {
		t.Run(fmt.Sprint(every), func(t *testing.T) {
			pages := newTailPages()
			var recorder commitRecorder
			slices := collectInSlices(t, pages.client(t), &recorder, every)
			if slices < 3 {
				t.Fatalf("slices = %d, want a listing longer than a slice", slices)
			}
			queried, rest := pages.counts()
			nodes := 0
			for _, sha := range pages.shas {
				nodes += queried[sha]
				if queried[sha] != 1 {
					t.Errorf("commit %s queried %d times, want once", sha[36:], queried[sha])
				}
			}
			if nodes != len(pages.shas) {
				t.Errorf("GraphQL nodes = %d over %d slices, want %d", nodes, slices, len(pages.shas))
			}
			wantREST := map[string]int{pages.unanswered: 1, pages.unanswered + "/pulls": 1, pages.more + "/pulls": 1}
			if !reflect.DeepEqual(rest, wantREST) {
				t.Errorf("REST lookups = %v, want %v", rest, wantREST)
			}
			requireSameTailResults(t, &recorder, want)
		})
	}
}

// A worker that yields after every checkpoint must not keep consumed answers: each checkpoint holds at most
// one batch, and none holds the answer of the commit it has just finished.
func TestCollectCommitFactsCheckpointDropsConsumedAnswers(t *testing.T) {
	want := unsplitTailRun(t)
	pages := newTailPages()
	var recorder commitRecorder
	largest, finished := 0, 0
	collectInSlices(t, pages.client(t), &recorder, 1, func(page models.ContributionPage) {
		var state nestedState
		if err := json.Unmarshal(page.Next.NestedState, &state); err != nil {
			t.Fatal(err)
		}
		if state.Parent == nil {
			return
		}
		facts := state.Parent.CommitFacts
		largest = max(largest, len(facts))
		if page.Next.NestedStep != "" || len(page.Events) == 0 {
			return
		}
		finished++
		if _, kept := facts[page.Next.ItemID]; kept {
			t.Errorf("the checkpoint that finishes commit %s still holds its answer", page.Next.ItemID[36:])
		}
	})
	if largest > commitFactsBatch {
		t.Errorf("a checkpoint holds %d answers, want at most %d", largest, commitFactsBatch)
	}
	if finished == 0 {
		t.Fatal("no checkpoint finished a commit inside a page")
	}
	requireSameTailResults(t, &recorder, want)
}

// A checkpoint that the previous release wrote has no GraphQL answers; the slice that resumes it queries the
// commits it consumes and keeps the answers for the slices after it.
func TestCollectCommitFactsResumesACheckpointWithoutAnswers(t *testing.T) {
	want := unsplitTailRun(t)
	pages := newTailPages()
	c := pages.client(t)
	var recorder commitRecorder
	checkpoints := 0
	err := Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), recorder.cursor, Options{}, func(page models.ContributionPage) error {
		if recorder.events == nil {
			recorder.events = map[string]models.Contribution{}
		}
		for _, event := range page.Events {
			recorder.events[event.EventID] = event
		}
		recorder.details = append(recorder.details, page.CommitDetails...)
		recorder.cursor = page.Next
		checkpoints++
		if checkpoints == 5 {
			return errSliceSpent
		}
		return nil
	})
	if !errors.Is(err, errSliceSpent) {
		t.Fatalf("first slice: %v", err)
	}
	var state map[string]json.RawMessage
	if err := json.Unmarshal(recorder.cursor.NestedState, &state); err != nil {
		t.Fatal(err)
	}
	var parent map[string]json.RawMessage
	if err := json.Unmarshal(state["parent"], &parent); err != nil {
		t.Fatal(err)
	}
	if _, ok := parent["commit_facts"]; !ok {
		t.Fatal("the checkpoint keeps no GraphQL answers")
	}
	delete(parent, "commit_facts")
	var errMarshal error
	if state["parent"], errMarshal = json.Marshal(parent); errMarshal != nil {
		t.Fatal(errMarshal)
	}
	if recorder.cursor.NestedState, errMarshal = json.Marshal(state); errMarshal != nil {
		t.Fatal(errMarshal)
	}
	before, _ := pages.counts()
	collectInSlices(t, c, &recorder, 7)
	after, _ := pages.counts()
	for _, sha := range pages.shas {
		if again := after[sha] - before[sha]; again > 1 {
			t.Errorf("commit %s queried %d times after the old checkpoint, want at most once", sha[36:], again)
		}
		if after[sha] == 0 {
			t.Errorf("commit %s never queried", sha[36:])
		}
	}
	requireSameTailResults(t, &recorder, want)
}
