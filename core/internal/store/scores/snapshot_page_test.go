package scores_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

const (
	boardInstallation = 11
	boardViewer       = 9
)

// newBoardFixture stores one default snapshot with n contributors and repositories and the given team rows.
func newBoardFixture(t testing.TB, n int, teams string) (*pgxpool.Pool, int64) {
	t.Helper()
	owner := testdb.New(t)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `INSERT INTO accounts (github_id, login, type) VALUES (1, 'acme', 'Organization');
		INSERT INTO installations (github_id, account_id, repository_selection) VALUES (11, 1, 'all');
		INSERT INTO users (github_id, login) VALUES (9, 'viewer'), (8, 'owner');
		INSERT INTO organization_members (installation_id, github_user_id, login, role) VALUES
			(11, 9, 'viewer', 'member'), (11, 8, 'owner', 'admin');
		INSERT INTO teams (installation_id, github_id, slug, name, privacy) VALUES
			(11, 50, 'open', 'Open', 'closed'), (11, 51, 'hidden', 'Hidden', 'secret'),
			(11, 52, 'mine', 'Mine', 'secret'), (11, 53, 'tied', 'Tied', 'closed');
		INSERT INTO team_memberships (installation_id, team_id, github_user_id, login, role) VALUES (11, 52, 9, 'viewer', 'member');`); err != nil {
		t.Fatal(err)
	}
	contributors := make([]string, n)
	repositories := make([]string, n)
	for i := range n {
		// Scores fall with i and repeat in pairs, so ranks have ties and other sorts differ from rank order.
		score := float64(n-i/2) + 0.5
		rank := i/2*2 + 1
		contributors[i] = fmt.Sprintf(`{"userId":%d,"userLogin":"user-%05d","score":%v,"rank":%d,"additions":%d,"deletions":%d,`+
			`"counts":{"commits":%d,"pullRequests":%d,"reviews":%d,"issues":%d},`+
			`"breakdown":{"commits":%v,"pullRequests":%v,"reviews":%v,"issues":%v,"comments":0,"penalties":0}}`,
			i+1, (i*7919)%n, score, rank, i%97, i%89, i%13, i%11, i%7, i%5, score/4, score/4, score/4, score/4)
		repositories[i] = fmt.Sprintf(`{"repoId":%d,"repoName":"acme/repo-%05d","score":%v,"rank":%d,"additions":%d,"deletions":%d,`+
			`"counts":{"commits":%d,"pullRequests":%d,"reviews":%d,"issues":%d},"breakdown":{}}`,
			i+1, (i*7919)%n, score, rank, i%97, i%89, i%13, i%11, i%7, i%5)
	}
	boards := `{"contributors":[` + strings.Join(contributors, ",") + `],"repositories":[` + strings.Join(repositories, ",") + `]`
	// The public board and the public report store the same boards without teams.
	if _, err := owner.Exec(ctx, `INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES (11, 1, 'default', $1), (11, 1, 'public', $2)`, boards+`,"teams":`+teams+`}`, boards+`}`); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.Exec(ctx, `INSERT INTO public_reports (login_key, login, status, scoreboards) VALUES ('acme', 'acme', 'ready', $1)`,
		boards+`}`); err != nil {
		t.Fatal(err)
	}
	var userID int64
	if err := owner.QueryRow(ctx, `SELECT id FROM users WHERE github_id = $1`, boardViewer).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	// Each user's grant belongs to a session; the statements run here without row security.
	var ownerID int64
	if err := owner.QueryRow(ctx, `SELECT id FROM users WHERE github_id = 8`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	testdb.Session(t, owner, userID, boardInstallation)
	testdb.Session(t, owner, ownerID, boardInstallation)
	return owner, userID
}

type boardRow struct {
	UserLogin string  `json:"userLogin"`
	RepoName  string  `json:"repoName"`
	TeamSlug  string  `json:"teamSlug"`
	TeamID    *int64  `json:"teamId"`
	Score     float64 `json:"score"`
	Rank      int     `json:"rank"`
}

func decodeRows(t testing.TB, raw json.RawMessage) []boardRow {
	t.Helper()
	var rows []boardRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return rows
}

func identity(row boardRow) string {
	return row.UserLogin + row.RepoName + row.TeamSlug
}

type boardPage struct {
	rows         json.RawMessage
	total        int64
	contributors int64
	repositories int64
}

type pageLoader func(t *testing.T, view, search, sort string, descending bool, offset, limit int) boardPage

// pageLoaders reads the member board, the public board and the public report, which store the same boards.
func pageLoaders(owner *pgxpool.Pool, userID int64) map[string]pageLoader {
	return map[string]pageLoader{
		"member": func(t *testing.T, view, search, sort string, descending bool, offset, limit int) boardPage {
			t.Helper()
			page, found, err := scores.LoadSnapshotPage(t.Context(), owner, boardInstallation, 1, userID, boardViewer, "default", view, search, sort,
				descending, offset, limit)
			if err != nil || !found {
				t.Fatalf("member page: found=%v err=%v", found, err)
			}
			if page.Counts.Teams != 0 {
				t.Fatalf("member page teams = %d", page.Counts.Teams)
			}
			return boardPage{page.Rows, page.Total, page.Counts.Contributors, page.Counts.Repositories}
		},
		"public": func(t *testing.T, view, search, sort string, descending bool, offset, limit int) boardPage {
			t.Helper()
			rows, total, counts, found, err := scores.LoadPublicSnapshotPage(t.Context(), owner, boardInstallation, 1, view, search, sort,
				descending, offset, limit)
			if err != nil || !found {
				t.Fatalf("public page: found=%v err=%v", found, err)
			}
			return boardPage{rows, total, counts.Contributors, counts.Repositories}
		},
		"report": func(t *testing.T, view, search, sort string, descending bool, offset, limit int) boardPage {
			t.Helper()
			rows, total, counts, found, err := publicreports.LoadScoresPage(t.Context(), owner, "acme", view, search, sort, descending, offset, limit)
			if err != nil || !found {
				t.Fatalf("report page: found=%v err=%v", found, err)
			}
			return boardPage{rows, total, counts.Contributors, counts.Repositories}
		},
	}
}

// The rank order reads each page straight from the stored board: the same rows, totals and counts in
// both directions as the stored order, for every offset, including pages past the end.
func TestRankPagesFollowTheStoredBoard(t *testing.T) {
	const n = 203
	owner, userID := newBoardFixture(t, n, `[]`)
	var stored struct{ Contributors, Repositories []boardRow }
	var raw []byte
	if err := owner.QueryRow(t.Context(), `SELECT result FROM score_snapshots WHERE installation_id = 11 AND query_key = 'default'`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	for name, load := range pageLoaders(owner, userID) {
		for _, view := range []string{scores.ViewContributors, scores.ViewRepositories} {
			board := stored.Contributors
			if view == scores.ViewRepositories {
				board = stored.Repositories
			}
			for _, descending := range []bool{false, true} {
				want := slices.Clone(board)
				if descending {
					slices.Reverse(want)
				}
				for _, limit := range []int{1, 25, 100} {
					for offset := 0; offset <= n+limit; offset += limit {
						page := load(t, view, "", "rank", descending, offset, limit)
						got := decodeRows(t, page.rows)
						expect := want[min(offset, n):min(offset+limit, n)]
						if len(got) != len(expect) {
							t.Fatalf("%s %s desc=%v offset=%d limit=%d: %d rows, want %d", name, view, descending, offset, limit, len(got), len(expect))
						}
						for i := range got {
							if identity(got[i]) != identity(expect[i]) || got[i].Rank != expect[i].Rank || got[i].Score != expect[i].Score {
								t.Fatalf("%s %s desc=%v offset=%d row %d = %+v, want %+v", name, view, descending, offset, i, got[i], expect[i])
							}
						}
						if page.total != n || page.contributors != n || page.repositories != n {
							t.Fatalf("%s %s totals = %+v", name, view, page)
						}
					}
				}
			}
		}
		// Search and other sorts still filter and sort the whole board.
		if page := load(t, scores.ViewContributors, "user-0000", "rank", false, 0, 25); page.total != 10 || len(decodeRows(t, page.rows)) != 10 ||
			page.contributors != n {
			t.Fatalf("%s searched rank page = %+v", name, page)
		}
		page := load(t, scores.ViewContributors, "", "name", true, 0, 3)
		if rows := decodeRows(t, page.rows); page.total != n || len(rows) != 3 || rows[0].UserLogin != "user-00202" || rows[2].UserLogin != "user-00200" {
			t.Fatalf("%s name page = %+v", name, rows)
		}
	}
}

// A hidden team keeps its place out of the viewer's ranks: ranks count only the teams the viewer may
// see, with ties shared, in the full snapshot, the export board and every page, before search and paging.
func TestTeamRanksCountOnlyVisibleTeams(t *testing.T) {
	owner, viewerID := newBoardFixture(t, 0, `[
		{"teamId":51,"teamSlug":"hidden","teamName":"Hidden","score":9,"rank":1},
		{"teamId":50,"teamSlug":"open","teamName":"Open","score":5,"rank":2},
		{"teamId":53,"teamSlug":"tied","teamName":"Tied","score":5,"rank":2},
		{"teamId":52,"teamSlug":"mine","teamName":"Mine","score":1,"rank":4}]`)
	ctx := t.Context()
	var ownerID int64
	if err := owner.QueryRow(ctx, `SELECT id FROM users WHERE github_id = 8`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	ranks := func(raw json.RawMessage) string {
		t.Helper()
		var parts []string
		for _, row := range decodeRows(t, raw) {
			if row.TeamID != nil {
				t.Fatalf("team id served: %s", raw)
			}
			parts = append(parts, fmt.Sprintf("%s:%d", row.TeamSlug, row.Rank))
		}
		return strings.Join(parts, ",")
	}
	for _, tc := range []struct {
		name     string
		userID   int64
		githubID int64
		want     string
	}{
		// The viewer cannot see the hidden team with more points, so the open teams share rank 1.
		{"member", viewerID, boardViewer, "open:1,tied:1,mine:3"},
		// The owner sees every team, so the stored ranks stay.
		{"owner", ownerID, 8, "hidden:1,open:2,tied:2,mine:4"},
	} {
		full, err := scores.LoadSnapshot(ctx, owner, boardInstallation, 1, tc.userID, tc.githubID, "default")
		if err != nil {
			t.Fatal(err)
		}
		var snapshot struct {
			Teams json.RawMessage `json:"teams"`
		}
		if err := json.Unmarshal(full, &snapshot); err != nil {
			t.Fatal(err)
		}
		if got := ranks(snapshot.Teams); got != tc.want {
			t.Fatalf("%s snapshot ranks = %s, want %s", tc.name, got, tc.want)
		}
		board, err := scores.LoadSnapshotBoard(ctx, owner, boardInstallation, 1, tc.userID, tc.githubID, "default", scores.ViewTeams)
		if err != nil {
			t.Fatal(err)
		}
		if got := ranks(board); got != tc.want {
			t.Fatalf("%s export board ranks = %s, want %s", tc.name, got, tc.want)
		}
		var pages []string
		for offset := range 4 {
			page, found, err := scores.LoadSnapshotPage(ctx, owner, boardInstallation, 1, tc.userID, tc.githubID, "default", scores.ViewTeams, "", "rank",
				false, offset, 1)
			if err != nil || !found {
				t.Fatalf("%s page %d: found=%v err=%v", tc.name, offset, found, err)
			}
			if got := ranks(page.Rows); got != "" {
				pages = append(pages, got)
			}
		}
		if got := strings.Join(pages, ","); got != tc.want {
			t.Fatalf("%s rank pages = %s, want %s", tc.name, got, tc.want)
		}
	}
	// A search, another sort order and the reverse order keep the visible ranks.
	for _, tc := range []struct {
		search, sort string
		descending   bool
		want         string
	}{
		{"mi", "rank", false, "mine:3"},
		{"", "name", false, "mine:3,open:1,tied:1"},
		{"", "rank", true, "mine:3,tied:1,open:1"},
	} {
		page, _, err := scores.LoadSnapshotPage(ctx, owner, boardInstallation, 1, viewerID, boardViewer, "default", scores.ViewTeams, tc.search, tc.sort,
			tc.descending, 0, 25)
		if err != nil {
			t.Fatal(err)
		}
		if got := ranks(page.Rows); got != tc.want || page.Counts.Teams != 3 {
			t.Fatalf("search %q sort %s desc=%v = %s (teams %d), want %s", tc.search, tc.sort, tc.descending, got, page.Counts.Teams, tc.want)
		}
	}
}

// BenchmarkLoadSnapshotPage reads the first, a middle and the last page of a large board in rank order.
func BenchmarkLoadSnapshotPage(b *testing.B) {
	const n = 10000
	owner, userID := newBoardFixture(b, n, `[]`)
	for _, tc := range []struct {
		name   string
		sort   string
		search string
	}{{"rank", "rank", ""}, {"commits", "commits", ""}, {"rank-search", "rank", "user-0"}} {
		for _, offset := range []int{0, n / 2, n - 25} {
			b.Run(fmt.Sprintf("%s/offset-%d", tc.name, offset), func(b *testing.B) {
				for b.Loop() {
					if _, _, err := scores.LoadSnapshotPage(b.Context(), owner, boardInstallation, 1, userID, boardViewer, "default",
						scores.ViewContributors, tc.search, tc.sort, false, offset, 25); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

// A cached generic plan serves every sort and search, so the rank page must not be built for other
// requests. A board of scalars cannot be read as rows, so building it there would fail the request.
func TestGenericPlanBuildsTheRankPageOnlyForRankPages(t *testing.T) {
	owner, userID := newBoardFixture(t, 0, `[]`)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES (11, 2, 'default', '{"contributors":["a","b"],"repositories":[],"teams":[]}')`); err != nil {
		t.Fatal(err)
	}
	tx, err := owner.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL plan_cache_mode = force_generic_plan`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		page, found, err := scores.LoadSnapshotPage(ctx, tx, boardInstallation, 2, userID, boardViewer, "default", scores.ViewContributors, "zz", "rank",
			false, 0, 25)
		if err != nil || !found || string(page.Rows) != "[]" || page.Total != 0 || page.Counts.Contributors != 2 {
			t.Fatalf("searched page = %s %d %+v found=%v err=%v", page.Rows, page.Total, page.Counts, found, err)
		}
	}
}
