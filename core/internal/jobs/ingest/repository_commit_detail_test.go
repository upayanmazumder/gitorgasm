package ingest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// commitDetailReads counts the statements that read stored commit statistics.
type commitDetailReads struct{ n atomic.Int32 }

func (r *commitDetailReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.Contains(data.SQL, "FROM contribution_commit_details") {
		r.n.Add(1)
	}
	return ctx
}

func (*commitDetailReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A page of commits reads the stored statistics of all its commits at once. Stored statistics win over
// GraphQL's, a commit GraphQL did not answer uses REST only for what is not stored, and new statistics are stored.
func TestCommitPageReadsStoredStatisticsOnce(t *testing.T) {
	f := newRepositoryFixture(t, models.Repository{ID: 30, Name: "repo", FullName: "org/repo"})
	sha := func(c byte) string { return strings.Repeat(string(c), 40) }
	storedAnswered, storedUnanswered, fresh, freshUnanswered, freshToo := sha('1'), sha('2'), sha('3'), sha('4'), sha('5')
	f.exec(t, `INSERT INTO contribution_commit_details (installation_id, repository_id, sha, additions, deletions)
		VALUES (11, 30, $1, 3, 1), (11, 30, $2, 5, 0)`, storedAnswered, storedUnanswered)
	facts := map[string]string{
		storedAnswered: `{"oid":%q,"additions":99,"deletions":99,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`,
		fresh:          `{"oid":%q,"additions":2,"deletions":2,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`,
		freshToo:       `{"oid":%q,"additions":1,"deletions":0,"associatedPullRequests":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`,
	}
	var commitReads atomic.Int32
	at := time.Now().Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	gh := repositoryTestGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/org/repo/commits":
			var commits []string
			for _, s := range []string{storedAnswered, storedUnanswered, fresh, freshUnanswered, freshToo} {
				commits = append(commits, fmt.Sprintf(`{"sha":%q,"author":{"id":7,"login":"alice"},"commit":{"committer":{"date":%q}}}`, s, at))
			}
			_, _ = io.WriteString(w, "["+strings.Join(commits, ",")+"]")
		case "/graphql":
			var body struct {
				Variables map[string]any `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode commit facts query: %v", err)
			}
			var nodes []string
			for i := 0; ; i++ {
				s, ok := body.Variables["c"+strconv.Itoa(i)].(string)
				if !ok {
					break
				}
				node := "null"
				if format, ok := facts[s]; ok {
					node = fmt.Sprintf(format, s)
				}
				nodes = append(nodes, fmt.Sprintf(`"c%d":%s`, i, node))
			}
			_, _ = io.WriteString(w, `{"data":{"repository":{`+strings.Join(nodes, ",")+`}}}`)
		case "/repos/org/repo/commits/" + freshUnanswered:
			commitReads.Add(1)
			_, _ = fmt.Fprintf(w, `{"sha":%q,"stats":{"additions":7,"deletions":1}}`, freshUnanswered)
		case "/repos/org/repo/commits/" + storedUnanswered:
			t.Error("read the statistics of a stored commit from GitHub")
			http.Error(w, `{"message":"unexpected"}`, http.StatusInternalServerError)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	})
	reads := &commitDetailReads{}
	config := f.worker.Config()
	config.ConnConfig.Tracer = reads
	traced, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(traced.Close)
	f.dispatch(t, 500)
	if err := (&RepositoryWorker{Pool: traced, GitHub: gh, Now: time.Now}).Work(t.Context(), f.job(t, 30)); err != nil {
		t.Fatal(err)
	}
	if n := reads.n.Load(); n != 1 {
		t.Errorf("stored statistics reads = %d for one page of five commits, want 1", n)
	}
	if n := commitReads.Load(); n != 1 {
		t.Errorf("repos/get-commit reads = %d, want 1 for the commit that is neither stored nor answered", n)
	}
	want := map[string][2]int64{storedAnswered: {3, 1}, storedUnanswered: {5, 0}, fresh: {2, 2}, freshUnanswered: {7, 1}, freshToo: {1, 0}}
	for s, stats := range want {
		var additions, deletions int64
		if err := f.owner.QueryRow(t.Context(), `SELECT (metadata->>'additions')::bigint, (metadata->>'deletions')::bigint FROM contribution_events
			WHERE installation_id = 11 AND repository_id = 30 AND event_id = $1`, "30:commit:"+s).Scan(&additions, &deletions); err != nil {
			t.Fatalf("commit event %s: %v", s[:4], err)
		}
		if additions != stats[0] || deletions != stats[1] {
			t.Errorf("commit event %s = +%d -%d, want +%d -%d", s[:4], additions, deletions, stats[0], stats[1])
		}
		if err := f.owner.QueryRow(t.Context(), `SELECT additions, deletions FROM contribution_commit_details
			WHERE installation_id = 11 AND repository_id = 30 AND sha = $1`, s).Scan(&additions, &deletions); err != nil {
			t.Fatalf("stored statistics %s: %v", s[:4], err)
		}
		if additions != stats[0] || deletions != stats[1] {
			t.Errorf("stored statistics %s = +%d -%d, want +%d -%d", s[:4], additions, deletions, stats[0], stats[1])
		}
	}
}
