package jobs_test

import (
	"strings"
	"testing"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/sync"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/webhooks"
	"github.com/upayanmazumder/gitorgasm/core/internal/testdb"
)

// A next relation in a later Link field, written without quotes, still continues the inventory.
func TestSyncFollowsNextLinkInLaterLinkField(t *testing.T) {
	f := &fakeGitHub{}
	pool, gh := setup(t, f)
	seedStale(t, pool)
	w := &sync.Worker{Pool: testdb.Worker(t, pool), Revocations: webhooks.NewSystem(testdb.System(t, pool)), GitHub: gh, Now: time.Now}
	if err := work(t, w); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("active repos = %v", got)
	}
	f.splitLink.Store(true)
	before := f.repositoryLists.Load()
	if err := work(t, w); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if got := activeRepos(t, pool); strings.Join(got, ",") != "api,infra,web" {
		t.Fatalf("after a split Link header, active repos = %v; the second page was dropped", got)
	}
	// The first sync may list again to confirm a removal; the second must read both of its pages.
	if n := f.repositoryLists.Load() - before; n != 2 {
		t.Fatalf("repository list reads of the second sync = %d, want both pages", n)
	}
}
