package scoring_test

import (
	"encoding/json"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

// Adding team ids to stored rows does not count as a changed board, so it sends no score notification.
func TestBoardsThatOnlyGainTeamIDsAreUnchanged(t *testing.T) {
	owner, _ := newProvisionalFixture(t)
	ctx := t.Context()
	if _, err := owner.Exec(ctx, `INSERT INTO score_snapshots (installation_id, generation, query_key, result)
		VALUES (11, 1, 'default', '{"contributors":[],"repositories":[],"teams":[{"teamSlug":"core","score":1}]}')`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		result string
		want   bool
	}{
		{`{"contributors":[],"repositories":[],"teams":[{"teamSlug":"core","score":1,"teamId":7}]}`, true},
		{`{"contributors":[],"repositories":[],"teams":[{"teamSlug":"core","score":2,"teamId":7}]}`, false},
	} {
		got, err := scores.WorkerDefaultBoardsUnchanged(ctx, owner, 11, 2, json.RawMessage(tc.result))
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("unchanged(%s) = %v, want %v", tc.result, got, tc.want)
		}
	}
}
