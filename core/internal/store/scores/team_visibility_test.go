package scores_test

import (
	"crypto/md5"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/analytics"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// Every reader of teams applies the same visibility rule: a team that is not secret, a secret team the viewer
// belongs to, or every team for an organization admin. The readers are the export board, the board pages,
// the visible-team digest and the overview team count.
func TestEveryTeamReaderAppliesTheSameVisibility(t *testing.T) {
	owner, viewerID := newBoardFixture(t, 0, `[
		{"teamId":51,"teamSlug":"hidden","teamName":"Hidden","score":9,"rank":1},
		{"teamId":50,"teamSlug":"open","teamName":"Open","score":5,"rank":2},
		{"teamId":53,"teamSlug":"tied","teamName":"Tied","score":5,"rank":2},
		{"teamId":52,"teamSlug":"mine","teamName":"Mine","score":1,"rank":4}]`)
	ctx := t.Context()
	// A signed-in user who is not in the synced member list sees only teams that are not secret.
	if _, err := owner.Exec(ctx, `INSERT INTO users (github_id, login) VALUES (7, 'outsider');
		INSERT INTO user_installations (user_id, installation_id) SELECT id, 11 FROM users WHERE github_id = 7`); err != nil {
		t.Fatal(err)
	}
	userID := func(githubID int64) int64 {
		t.Helper()
		var id int64
		if err := owner.QueryRow(ctx, `SELECT id FROM users WHERE github_id = $1`, githubID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	// The outsider's grant belongs to a session, as the fixture's other users' grants do.
	testdb.Session(t, owner, userID(7), boardInstallation)
	slug := map[int64]string{50: "open", 51: "hidden", 52: "mine", 53: "tied"}
	for _, tc := range []struct {
		name     string
		userID   int64
		githubID int64
		visible  []int64
	}{
		{"member of a secret team", viewerID, boardViewer, []int64{50, 52, 53}},
		{"organization admin", userID(8), 8, []int64{50, 51, 52, 53}},
		{"not a member", userID(7), 7, []int64{50, 53}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := make([]string, 0, len(tc.visible))
			ids := make([]string, 0, len(tc.visible))
			for _, id := range tc.visible {
				want = append(want, slug[id])
				ids = append(ids, strconv.FormatInt(id, 10))
			}
			slices.Sort(want)
			slugs := func(rows []boardRow) []string {
				got := make([]string, 0, len(rows))
				for _, row := range rows {
					got = append(got, row.TeamSlug)
				}
				slices.Sort(got)
				return got
			}

			board, err := scores.LoadSnapshotBoard(ctx, owner, boardInstallation, 1, tc.userID, tc.githubID, "default", scores.ViewTeams)
			if err != nil {
				t.Fatal(err)
			}
			if got := slugs(decodeRows(t, board)); !slices.Equal(got, want) {
				t.Errorf("export board teams = %v, want %v", got, want)
			}

			page, found, err := scores.LoadSnapshotPage(ctx, owner, boardInstallation, 1, tc.userID, tc.githubID, "default", scores.ViewTeams,
				"", "rank", false, 0, 25)
			if err != nil || !found {
				t.Fatalf("page: found=%v err=%v", found, err)
			}
			if got := slugs(decodeRows(t, page.Rows)); !slices.Equal(got, want) || page.Counts.Teams != int64(len(want)) {
				t.Errorf("page teams = %v (count %d), want %v", got, page.Counts.Teams, want)
			}

			digest, err := scores.VisibleTeamsDigest(ctx, owner, boardInstallation, tc.userID, tc.githubID)
			if err != nil {
				t.Fatal(err)
			}
			sum := md5.Sum([]byte(strings.Join(ids, ",")))
			if digest != hex.EncodeToString(sum[:]) {
				t.Errorf("visible-team digest does not match teams %v", tc.visible)
			}

			overview, err := analytics.ReadOverview(ctx, owner, boardInstallation, tc.userID, tc.githubID, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if overview.TeamCount != int64(len(want)) {
				t.Errorf("overview team count = %d, want %d", overview.TeamCount, len(want))
			}
		})
	}
}
