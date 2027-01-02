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
func TestFullPassAcknowledgesTheQuarantinedRevisionItCovered(t *testing.T) {
	for _, tc := range []struct {
		name  string
		later bool // the revision was requested after the repository's collection began
	}{{"covered", false}, {"newer", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			for _, scope := range []string{"pull:8", "comment:9"} {
				f.mark(t, scope, false, false)
				f.fail(t, f.dirty(t, sourceTime.Add(time.Hour)), true)
			}
			if tc.later {
				f.exec(t, `UPDATE contribution_dirty_sources SET requested_at = now() + interval '1 hour' WHERE source_scope = 'pull:8'`)
			}
			f.fullPass(t, 2, true, map[string]models.Contribution{"pr-8": contribution("pr-8", "pr_open", "pull:8", sourceTime)})
			if got := f.dirtyExists(t, "pull:8"); got != tc.later {
				t.Fatalf("quarantined pull:8 kept = %v, want %v", got, tc.later)
			}
			if !f.dirtyExists(t, "comment:9") {
				t.Fatal("a quarantined source the pass did not read was acknowledged")
			}
		})
	}
}
