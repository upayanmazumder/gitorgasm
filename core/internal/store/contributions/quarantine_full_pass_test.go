package contributions_test

import (
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func (f fixture) dirtyExists(t *testing.T, scope string) bool {
	t.Helper()
	var ok bool
	if err := f.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM contribution_dirty_sources
		WHERE installation_id = 11 AND repository_id = 101 AND source_scope = $1)`, scope).Scan(&ok); err != nil {
		t.Fatal(err)
	}
	return ok
}

// A full pass that read and published a quarantined object acknowledges the revision it covered; a newer one stays.
// The pass reads pull:8 as a completed scope, comment:9 through the completed comment kind and issue:10 as a staged event.
func TestFullPassAcknowledgesTheQuarantinedRevisionItCovered(t *testing.T) {
	read := []string{"pull:8", "comment:9", "issue:10"}
	for _, tc := range []struct {
		name  string
		later bool // the revision was requested after the repository's collection began
	}{{"covered", false}, {"newer", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			for _, scope := range append(read, "review_comment:11") {
				f.mark(t, scope, false, false)
				f.fail(t, f.dirty(t, sourceTime.Add(time.Hour)), true)
			}
			if tc.later {
				f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = now() + interval '1 hour' WHERE source_scope <> 'review_comment:11'`)
			}
			f.fullPass(t, 2, true, map[string]models.Contribution{
				"pr-8":     contribution("pr-8", "pr_open", "pull:8", sourceTime),
				"issue-10": contribution("issue-10", "issue_open", "issue:10", sourceTime),
			})
			for _, scope := range read {
				if got := f.dirtyExists(t, scope); got != tc.later {
					t.Errorf("quarantined %s kept = %v, want %v", scope, got, tc.later)
				}
			}
			if !f.dirtyExists(t, "review_comment:11") {
				t.Error("a quarantined source the pass did not read was acknowledged")
			}
		})
	}
}
