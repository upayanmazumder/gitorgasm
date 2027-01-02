package contributions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// A merged pull request inside the test window.
const mergedNode = `{"number":3,"mergedAt":"2026-10-26T17:00:00Z"}`

func repeatSHA(c byte) string { return strings.Repeat(string(c), 40) }

func commitJSON(sha, date string) string {
	return fmt.Sprintf(`{"sha":%q,"author":{"id":1,"login":"alice"},"commit":{"committer":{"date":%q}}}`, sha, date)
}

// commitFactsJSON is one GraphQL commit answer. Each pull is a JSON association node.
func commitFactsJSON(sha string, additions, deletions int, hasNextPage bool, pulls ...string) string {
	return fmt.Sprintf(`{"oid":%q,"additions":%d,"deletions":%d,"associatedPullRequests":{"pageInfo":{"hasNextPage":%t},"nodes":[%s]}}`,
		sha, additions, deletions, hasNextPage, strings.Join(pulls, ","))
}

// commitFactsRequest returns the SHAs of a commit facts query in alias order. It fails the test when a SHA
// travels in the query text or when the repository variables are wrong.
func commitFactsRequest(t *testing.T, r *http.Request) []string {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
		t.Errorf("commit facts request = %s %s", r.Method, r.URL.Path)
	}
	var body struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Errorf("decode commit facts query: %v", err)
		return nil
	}
	if body.Variables["owner"] != "org" || body.Variables["name"] != "repo" {
		t.Errorf("repository variables = %v", body.Variables)
	}
	var shas []string
	for i := 0; ; i++ {
		sha, ok := body.Variables["c"+strconv.Itoa(i)].(string)
		if !ok {
			break
		}
		if len(sha) == 40 && strings.Contains(body.Query, sha) {
			t.Errorf("SHA %s is in the query text, not a variable", sha)
		}
		shas = append(shas, sha)
	}
	if len(body.Variables) != len(shas)+2 {
		t.Errorf("variables = %v for %d SHAs", body.Variables, len(shas))
	}
	return shas
}

// commitFactsResponse answers each requested SHA with its object from facts, or null when facts has none.
func commitFactsResponse(shas []string, facts map[string]string) string {
	nodes := make([]string, len(shas))
	for i, sha := range shas {
		node, ok := facts[sha]
		if !ok {
			node = "null"
		}
		nodes[i] = fmt.Sprintf(`"c%d":%s`, i, node)
	}
	return `{"data":{"repository":{` + strings.Join(nodes, ",") + `}}}`
}

// graphQLCommitFacts answers a commit facts query from facts, a JSON object per SHA.
func graphQLCommitFacts(t *testing.T, r *http.Request, facts map[string]string) string {
	t.Helper()
	return commitFactsResponse(commitFactsRequest(t, r), facts)
}

type queryLog struct {
	mu      sync.Mutex
	queries [][]string
}

func (l *queryLog) add(shas []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.queries = append(l.queries, shas)
}

func (l *queryLog) all() [][]string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.queries)
}

// commitRecorder stages what Collect emits, as the durable store would, and resumes from the last cursor.
type commitRecorder struct {
	events  map[string]models.Contribution
	details []models.ContributionCommitDetail
	cursor  models.ContributionCursor
}

func (r *commitRecorder) collect(t *testing.T, c *github.Client, options Options) error {
	t.Helper()
	return Collect(t.Context(), c.Installation(42), 99, "org", "repo", testWindow(t), r.cursor, options, func(page models.ContributionPage) error {
		if r.events == nil {
			r.events = map[string]models.Contribution{}
		}
		for _, event := range page.Events {
			r.events[event.EventID] = event
		}
		r.details = append(r.details, page.CommitDetails...)
		r.cursor = page.Next
		return nil
	})
}

// emptyPhase answers the phases after commits and rejects any per-commit REST lookup.
func emptyPhase(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	switch r.URL.Path {
	case "/repos/org/repo/pulls", "/repos/org/repo/issues", "/repos/org/repo/issues/comments", "/repos/org/repo/pulls/comments":
		_, _ = fmt.Fprint(w, "[]")
	default:
		t.Errorf("unexpected request %s", r.URL)
		w.WriteHeader(http.StatusNotFound)
	}
}

func requireCommitStats(t *testing.T, recorder *commitRecorder, sha string, additions, deletions int64, merged bool) {
	t.Helper()
	event, ok := recorder.events["99:commit:"+sha]
	if !ok {
		t.Errorf("no commit event for %s", sha)
		return
	}
	got := event.Metadata
	if got.Additions == nil || *got.Additions != additions || got.Deletions == nil || *got.Deletions != deletions || got.IsInMergedPR != merged {
		t.Errorf("commit %s metadata = %+v, want additions %d deletions %d merged %t", sha[:4], got, additions, deletions, merged)
	}
}

func TestCollectCommitFactsUseGraphQLBatch(t *testing.T) {
	shas := []string{repeatSHA('1'), repeatSHA('2'), repeatSHA('3')}
	late, orphan := repeatSHA('4'), repeatSHA('5')
	var log queryLog
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitJSON(shas[0], "2026-10-26T01:00:00Z")+","+commitJSON(shas[1], "2026-10-26T02:00:00Z")+","+
				commitJSON(shas[2], "2026-10-26T03:00:00Z")+","+commitJSON(late, contributionUntil)+","+
				fmt.Sprintf(`{"sha":%q,"author":null,"commit":{"committer":{"date":"2026-10-26T04:00:00Z"}}}]`, orphan))
		case "/graphql":
			requested := commitFactsRequest(t, r)
			log.add(requested)
			_, _ = fmt.Fprint(w, commitFactsResponse(requested, map[string]string{
				shas[0]: commitFactsJSON(shas[0], 3, 2, false),
				shas[1]: commitFactsJSON(shas[1], 0, 5, false, mergedNode),
				shas[2]: commitFactsJSON(shas[2], 7, 0, false),
			}))
		default:
			emptyPhase(t, w, r)
		}
	})
	before := commitMetricSnapshot(t)
	var recorder commitRecorder
	if err := recorder.collect(t, c, Options{}); err != nil {
		t.Fatal(err)
	}
	if queries := log.all(); len(queries) != 1 || !slices.Equal(queries[0], shas) {
		t.Fatalf("queries = %v, want one query for only the in-window commits %v", queries, shas)
	}
	if len(recorder.events) != 3 {
		t.Fatalf("events = %v, want one per in-window commit", recorder.events)
	}
	requireCommitStats(t, &recorder, shas[0], 3, 2, false)
	requireCommitStats(t, &recorder, shas[1], 0, 5, true)
	requireCommitStats(t, &recorder, shas[2], 7, 0, false)
	want := []models.ContributionCommitDetail{{SHA: shas[0], Additions: 3, Deletions: 2}, {SHA: shas[1], Additions: 0, Deletions: 5}, {SHA: shas[2], Additions: 7, Deletions: 0}}
	if !slices.Equal(recorder.details, want) {
		t.Errorf("commit details = %v, want %v", recorder.details, want)
	}
	requireCommitMetricDelta(t, before, map[string]float64{
		"repos/list-commits": 1, "graphql/commit-facts": 1, "miss": 3, "window": 3, "graphql": 3,
	})
}

func TestCollectCommitFactsChunksAtFifty(t *testing.T) {
	const count = 120
	shas := make([]string, count)
	commits := make([]string, count)
	facts := make(map[string]string, count)
	for i := range shas {
		shas[i] = fmt.Sprintf("%040x", i+1)
		commits[i] = commitJSON(shas[i], "2026-10-26T01:00:00Z")
		facts[shas[i]] = commitFactsJSON(shas[i], i, 0, false)
	}
	var log queryLog
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+strings.Join(commits, ",")+"]")
		case "/graphql":
			requested := commitFactsRequest(t, r)
			log.add(requested)
			_, _ = fmt.Fprint(w, commitFactsResponse(requested, facts))
		default:
			emptyPhase(t, w, r)
		}
	})
	var recorder commitRecorder
	if err := recorder.collect(t, c, Options{}); err != nil {
		t.Fatal(err)
	}
	var sizes []int
	var flat []string
	for _, query := range log.all() {
		sizes = append(sizes, len(query))
		flat = append(flat, query...)
	}
	if !slices.Equal(sizes, []int{50, 50, 20}) || !slices.Equal(flat, shas) {
		t.Fatalf("query sizes = %v, want 50, 50, 20 covering each SHA once in order", sizes)
	}
	if len(recorder.events) != count {
		t.Fatalf("events = %d, want %d", len(recorder.events), count)
	}
}

func TestCollectCommitFactsFallsBackPerCommit(t *testing.T) {
	okFirst, unanswered, more := repeatSHA('1'), repeatSHA('2'), repeatSHA('3')
	wrongObject, missingStat, negativeStat, missingList, okLast := repeatSHA('4'), repeatSHA('5'), repeatSHA('6'), repeatSHA('7'), repeatSHA('8')
	order := []string{okFirst, unanswered, more, wrongObject, missingStat, negativeStat, missingList, okLast}
	facts := map[string]string{
		okFirst: commitFactsJSON(okFirst, 5, 2, false),
		// unanswered has no entry, so GraphQL answers null for it.
		more:         commitFactsJSON(more, 5, 2, true),
		wrongObject:  commitFactsJSON(okFirst, 5, 2, false),
		missingStat:  fmt.Sprintf(`{"oid":%q,"additions":null,"deletions":2,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`, missingStat),
		negativeStat: commitFactsJSON(negativeStat, 5, -1, false),
		missingList:  fmt.Sprintf(`{"oid":%q,"additions":5,"deletions":2,"associatedPullRequests":null}`, missingList),
		okLast:       commitFactsJSON(okLast, 5, 2, false),
	}
	commits := make([]string, len(order))
	for i, sha := range order {
		commits[i] = commitJSON(sha, "2026-10-26T01:00:00Z")
	}
	var mu sync.Mutex
	details, associations := map[string]int{}, map[string]int{}
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+strings.Join(commits, ",")+"]")
		case r.URL.Path == "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
		case strings.HasPrefix(r.URL.Path, "/repos/org/repo/commits/"):
			rest := strings.TrimPrefix(r.URL.Path, "/repos/org/repo/commits/")
			mu.Lock()
			if sha, ok := strings.CutSuffix(rest, "/pulls"); ok {
				associations[sha]++
				_, _ = fmt.Fprint(w, "[]")
			} else {
				details[rest]++
				_, _ = fmt.Fprintf(w, `{"sha":%q,"stats":{"additions":7,"deletions":1}}`, rest)
			}
			mu.Unlock()
		default:
			emptyPhase(t, w, r)
		}
	})
	before := commitMetricSnapshot(t)
	var recorder commitRecorder
	if err := recorder.collect(t, c, Options{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	wantDetails := map[string]int{unanswered: 1, wrongObject: 1, missingStat: 1, negativeStat: 1, missingList: 1}
	wantAssociations := map[string]int{unanswered: 1, more: 1, wrongObject: 1, missingStat: 1, negativeStat: 1, missingList: 1}
	if fmt.Sprint(details) != fmt.Sprint(wantDetails) || fmt.Sprint(associations) != fmt.Sprint(wantAssociations) {
		t.Fatalf("REST lookups: statistics %v, associations %v; want %v and %v", details, associations, wantDetails, wantAssociations)
	}
	if len(recorder.events) != len(order) || len(recorder.details) != len(order) {
		t.Fatalf("events = %d, details = %d, want %d of each", len(recorder.events), len(recorder.details), len(order))
	}
	// GraphQL statistics for answered commits. REST statistics only where GraphQL could not give valid ones.
	for _, sha := range []string{okFirst, more, okLast} {
		requireCommitStats(t, &recorder, sha, 5, 2, false)
	}
	for _, sha := range []string{unanswered, wrongObject, missingStat, negativeStat, missingList} {
		requireCommitStats(t, &recorder, sha, 7, 1, false)
	}
	requireCommitMetricDelta(t, before, map[string]float64{
		"repos/list-commits": 1, "graphql/commit-facts": 1, "repos/get-commit": 5, "repos/list-pull-requests-associated-with-commit": 6,
		"miss": 8, "window": 8, "graphql": 2, "rest": 6,
	})
}

// GitHub declares PullRequestConnection.nodes nullable. A null list was never read, so it cannot show
// that no pull request merged, even when no further page follows. An empty list was read.
func TestCollectCommitFactsNullAssociationNodesUseREST(t *testing.T) {
	unread, empty := repeatSHA('1'), repeatSHA('2')
	facts := map[string]string{
		unread: fmt.Sprintf(`{"oid":%q,"additions":5,"deletions":2,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},"nodes":null}}`, unread),
		empty:  commitFactsJSON(empty, 3, 1, false),
	}
	var mu sync.Mutex
	associations := map[string]int{}
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitJSON(unread, "2026-10-26T01:00:00Z")+","+commitJSON(empty, "2026-10-26T02:00:00Z")+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
		case "/repos/org/repo/commits/" + unread + "/pulls":
			mu.Lock()
			associations[unread]++
			mu.Unlock()
			_, _ = fmt.Fprint(w, "["+mergedPull+"]")
		default:
			emptyPhase(t, w, r) // Any other per-commit request fails the test, including repos/get-commit.
		}
	})
	before := commitMetricSnapshot(t)
	var recorder commitRecorder
	if err := recorder.collect(t, c, Options{}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if fmt.Sprint(associations) != fmt.Sprint(map[string]int{unread: 1}) {
		t.Fatalf("REST association reads = %v, want one for the unread list only", associations)
	}
	// The merged flag comes from REST. The statistics stay with GraphQL for both commits.
	requireCommitStats(t, &recorder, unread, 5, 2, true)
	requireCommitStats(t, &recorder, empty, 3, 1, false)
	want := []models.ContributionCommitDetail{{SHA: unread, Additions: 5, Deletions: 2}, {SHA: empty, Additions: 3, Deletions: 1}}
	if !slices.Equal(recorder.details, want) {
		t.Errorf("commit details = %v, want %v", recorder.details, want)
	}
	requireCommitMetricDelta(t, before, map[string]float64{
		"repos/list-commits": 1, "graphql/commit-facts": 1, "repos/list-pull-requests-associated-with-commit": 1,
		"miss": 2, "window": 2, "graphql": 1, "rest": 1,
	})
}

func TestCollectCommitFactsMergedEndsEarly(t *testing.T) {
	early, afterWindow, open := repeatSHA('1'), repeatSHA('2'), repeatSHA('3')
	facts := map[string]string{
		// More associations exist, but one merged inside the window already decides the flag.
		early: commitFactsJSON(early, 1, 0, true, mergedNode),
		// Merged at the exclusive window end, and still open, do not count.
		afterWindow: commitFactsJSON(afterWindow, 2, 0, false, `{"number":4,"mergedAt":"`+contributionUntil+`"}`),
		open:        commitFactsJSON(open, 3, 0, false, `{"number":5,"mergedAt":null}`),
	}
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitJSON(early, "2026-10-26T01:00:00Z")+","+commitJSON(afterWindow, "2026-10-26T02:00:00Z")+","+commitJSON(open, "2026-10-26T03:00:00Z")+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, facts))
		default:
			emptyPhase(t, w, r)
		}
	})
	before := commitMetricSnapshot(t)
	var recorder commitRecorder
	if err := recorder.collect(t, c, Options{}); err != nil {
		t.Fatal(err)
	}
	requireCommitStats(t, &recorder, early, 1, 0, true)
	requireCommitStats(t, &recorder, afterWindow, 2, 0, false)
	requireCommitStats(t, &recorder, open, 3, 0, false)
	requireCommitMetricDelta(t, before, map[string]float64{
		"repos/list-commits": 1, "graphql/commit-facts": 1, "miss": 3, "window": 3, "graphql": 3,
	})
}

func TestCollectCommitFactsRateLimitKeepsCursor(t *testing.T) {
	first, second := repeatSHA('1'), repeatSHA('2')
	var limited atomic.Bool
	limited.Store(true)
	var log queryLog
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			if r.URL.Query().Get("page") == "2" {
				_, _ = fmt.Fprint(w, "["+commitJSON(second, "2026-10-26T02:00:00Z")+"]")
				return
			}
			w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?page=2>; rel="next"`, r.Host, r.URL.Path))
			_, _ = fmt.Fprint(w, "["+commitJSON(first, "2026-10-26T01:00:00Z")+"]")
		case "/graphql":
			requested := commitFactsRequest(t, r)
			log.add(requested)
			if requested[0] == second && limited.Load() {
				w.Header().Set("X-RateLimit-Resource", "graphql")
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10))
				_, _ = fmt.Fprint(w, `{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`)
				return
			}
			facts := make(map[string]string, len(requested))
			for _, sha := range requested {
				facts[sha] = commitFactsJSON(sha, 1, 0, false)
			}
			_, _ = fmt.Fprint(w, commitFactsResponse(requested, facts))
		default:
			emptyPhase(t, w, r)
		}
	})
	var recorder commitRecorder
	err := recorder.collect(t, c, Options{})
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != github.KindRateLimited || apiErr.RetryAfter <= 0 {
		t.Fatalf("error = %v, want a rate limit with a wait", err)
	}
	if _, ok := recorder.events["99:commit:"+second]; ok || len(recorder.events) != 1 {
		t.Fatalf("events after the failed query = %v, want only the first page's commit", recorder.events)
	}
	if !strings.Contains(recorder.cursor.Next, "page=2") || recorder.cursor.ItemID != "" || recorder.cursor.Phase != models.PhaseCommits {
		t.Fatalf("cursor moved past the failed page: %+v", recorder.cursor)
	}

	limited.Store(false)
	if err := recorder.collect(t, c, Options{}); err != nil {
		t.Fatal(err)
	}
	requireCommitStats(t, &recorder, second, 1, 0, false)
	if recorder.cursor.Phase != models.PhaseDone {
		t.Fatalf("unfinished cursor: %+v", recorder.cursor)
	}
	if got := log.all(); !slices.EqualFunc(got, [][]string{{first}, {second}, {second}}, slices.Equal) {
		t.Fatalf("queries = %v, want the first page once and the second page twice", got)
	}
}

func TestCollectCommitFactsUsesDurableDetail(t *testing.T) {
	known, fresh := repeatSHA('1'), repeatSHA('2')
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitJSON(known, "2026-10-26T01:00:00Z")+","+commitJSON(fresh, "2026-10-26T02:00:00Z")+","+
				commitJSON(repeatSHA('3'), contributionUntil)+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, graphQLCommitFacts(t, r, map[string]string{
				known: commitFactsJSON(known, 99, 99, false),
				fresh: commitFactsJSON(fresh, 6, 1, false),
			}))
		default:
			emptyPhase(t, w, r)
		}
	})
	var reads queryLog
	options := Options{CommitDetails: func(_ context.Context, shas []string) (map[string]models.ContributionCommitDetail, error) {
		reads.add(shas)
		details := map[string]models.ContributionCommitDetail{}
		if slices.Contains(shas, known) {
			details[known] = models.ContributionCommitDetail{SHA: known, Additions: 4, Deletions: 1}
		}
		return details, nil
	}}
	before := commitMetricSnapshot(t)
	var recorder commitRecorder
	if err := recorder.collect(t, c, options); err != nil {
		t.Fatal(err)
	}
	if got := reads.all(); !slices.EqualFunc(got, [][]string{{known, fresh}}, slices.Equal) {
		t.Errorf("stored statistics reads = %v, want one read for the page's in-window commits", got)
	}
	requireCommitStats(t, &recorder, known, 4, 1, false)
	requireCommitStats(t, &recorder, fresh, 6, 1, false)
	if want := []models.ContributionCommitDetail{{SHA: fresh, Additions: 6, Deletions: 1}}; !slices.Equal(recorder.details, want) {
		t.Errorf("commit details = %v, want only the commit without a durable record: %v", recorder.details, want)
	}
	requireCommitMetricDelta(t, before, map[string]float64{
		"repos/list-commits": 1, "graphql/commit-facts": 1, "durable_hit": 1, "miss": 1, "window": 2, "graphql": 2,
	})
}

func TestCollectCommitFactsMissingRepository(t *testing.T) {
	c, _ := contributionClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			_, _ = fmt.Fprint(w, "["+commitJSON(repeatSHA('1'), "2026-10-26T01:00:00Z")+"]")
		case "/graphql":
			_, _ = fmt.Fprint(w, `{"data":{"repository":null}}`)
		default:
			emptyPhase(t, w, r)
		}
	})
	var recorder commitRecorder
	err := recorder.collect(t, c, Options{})
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != github.KindNotFound || apiErr.Operation != commitFactsOperation {
		t.Fatalf("error = %v, want a not found error from %s", err, commitFactsOperation)
	}
	if len(recorder.events) != 0 || len(recorder.details) != 0 {
		t.Fatalf("emitted facts for a missing repository: %v %v", recorder.events, recorder.details)
	}
}
