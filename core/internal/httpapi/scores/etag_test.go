package scores

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/ordering"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/internal/paging"
	"github.com/upayanmazumder/gitorgasm/core/internal/httpapi/response"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
)

// A validator from the release before visible team ranks names the same state but an older body, so it
// must not match now.
func TestScoreETagDoesNotMatchTheEarlierBody(t *testing.T) {
	state := scores.ScoringState{ScoredGeneration: 3}
	board := boardParams{View: scores.ViewTeams, Sort: ordering.Sort{Key: "rank"}, Page: paging.Params{Page: 1, PerPage: 25}}
	got, err := scoreETag(state, true, 7, "digest", board)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	earlier := response.ETag([]byte(strings.Join([]string{
		strconv.FormatInt(state.ScoredGeneration, 10), board.View, "1", "25", "", "rank", "asc", "false", "true", "7", "digest", string(encoded),
	}, "|")))
	if got == earlier {
		t.Fatalf("ETag %s still validates the earlier body", got)
	}
}
