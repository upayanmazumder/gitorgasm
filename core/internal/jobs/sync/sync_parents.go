package sync

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// maxParentLookups bounds one sync's repository reads for fork parents, as maxMoveChecks bounds ownership lookups.
// Forks without a stored parent are looked up first; forks with one use what is left.
const maxParentLookups = 100

// parentRecheckEvery spreads the lookups of forks with a stored parent over this many days, by repository ID.
const parentRecheckEvery = 7

// parentLookupDelay is how long a sync waits before it looks up the forks that did not fit in maxParentLookups.
const parentLookupDelay = time.Minute

// errParentLookupsDeferred ends a sync before a fork without a stored parent is looked up past maxParentLookups.
// Such a fork would otherwise be collected as if it were no fork, so the sync resumes after parentLookupDelay
// instead of queueing the collection.
var errParentLookupsDeferred = errors.New("fork parent lookups deferred to the next attempt")

// parentLookups is one sync's state of its parent lookups.
type parentLookups struct {
	// at is the sync's start; its day picks the stored parents that this sync checks again.
	at time.Time
	// every is the rotation in days; zero means parentRecheckEvery.
	every int
	// reads counts the repository reads spent on parents.
	reads int
	// paused is the rate limit that stopped the lookups; forks with a stored parent keep it.
	paused error
	// due holds the forks with a stored parent that this sync checks again after the listing.
	due map[int64]tenancy.Fork
	// parents caches the reads of private parents by full name: the branch, or "" when the parent cannot be read.
	parents map[string]string
}

func newParentLookups(at time.Time, every int) *parentLookups {
	return &parentLookups{at: at, every: every, due: map[int64]tenancy.Fork{}, parents: map[string]string{}}
}

// recheckDue reports whether this sync's day is the one in the rotation on which a stored parent is checked again.
func (l *parentLookups) recheckDue(repositoryID int64) bool {
	every := int64(l.every)
	if every <= 0 {
		every = parentRecheckEvery
	}
	day := l.at.Unix() / int64(24*time.Hour/time.Second)
	return (day+repositoryID)%every == 0
}

// rateLimited reports whether a rate limit stopped this sync's lookups.
func (l *parentLookups) rateLimited() bool { return l.paused != nil }

// spend takes one repository read from the budget, or reports that none is left.
func (l *parentLookups) spend() bool {
	if l.reads >= maxParentLookups {
		return false
	}
	l.reads++
	return true
}

// resolveForkParents looks up the parent of every fork on the page that has no stored parent, and keeps the forks
// with a stored parent whose day in the rotation has come for recheckForkParents. A private parent is read with the
// same installation: one it cannot read is stored by name without a branch. A fork without a stored parent is never
// left for later in a sync that succeeds: past the budget or after a rate limit the sync ends with an error.
func (w *Worker) resolveForkParents(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], lookups *parentLookups, page []models.Repository) error {
	ids := make([]int64, 0, len(page))
	for _, r := range page {
		if r.Fork {
			ids = append(ids, r.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var forks []tenancy.Fork
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		forks, err = tenancy.Forks(ctx, tx, id, ids)
		return err
	}); err != nil {
		return err
	}
	for _, fork := range forks {
		if fork.Resolved {
			if lookups.recheckDue(fork.ID) {
				lookups.due[fork.ID] = fork
			}
			continue
		}
		if lookups.paused != nil {
			return lookups.paused
		}
		if err := w.checkForkParent(ctx, conn, id, client, lookups, fork); err != nil {
			return err
		}
	}
	return nil
}

// recheckForkParents looks up the stored parents due on this sync's day, so a moved parent, a renamed parent branch
// or a parent that became readable or unreadable replaces the stored one. It uses the reads the forks without a
// parent left; a day's slice larger than that starts at an hourly offset, so the day's later syncs reach the rest.
func (w *Worker) recheckForkParents(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], lookups *parentLookups) error {
	if len(lookups.due) == 0 || lookups.rateLimited() {
		return nil
	}
	ids := slices.Sorted(maps.Keys(lookups.due))
	start := int(lookups.at.Unix() / int64(time.Hour/time.Second) * maxParentLookups % int64(len(ids)))
	for i := range ids {
		if lookups.rateLimited() || lookups.reads >= maxParentLookups {
			return nil
		}
		if err := w.checkForkParent(ctx, conn, id, client, lookups, lookups.due[ids[(start+i)%len(ids)]]); err != nil {
			return err
		}
	}
	return nil
}

// checkForkParent looks up one fork's parent and stores it when it changed. A fork that already has a stored parent
// keeps it when a lookup fails for any reason but a failure of the installation's credential or request budget.
// A change of the stored parent recounts the fork's commits.
func (w *Worker) checkForkParent(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], lookups *parentLookups, fork tenancy.Fork) error {
	owner, name, ok := strings.Cut(fork.FullName, "/")
	if !ok {
		return nil
	}
	parentName, parentBranch, err := w.lookUpParent(ctx, id, owner, name, lookups)
	if errors.Is(err, errParentLookupsDeferred) {
		if fork.Resolved {
			return nil
		}
		return err
	}
	if err != nil {
		if github.IsKind(err, github.KindRateLimited) {
			lookups.paused = err
		}
		if execution.InstallationFailure(err) {
			return err
		}
		if fork.Resolved {
			return nil // The lookup is best effort once a parent is stored, so a failure keeps it.
		}
		if parentName == "" {
			return err
		}
		// Only the private parent's own read failed: a fork seen for the first time stores the parent as the fork
		// names it, as before, and a later sync checks whether it can be read.
	}
	if parentName == "" && fork.Resolved {
		return nil // The fork itself is hidden, which says nothing new about its parent.
	}
	return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		changed, err := tenancy.SetRepositoryParent(ctx, tx, id, fork.ID, parentName, parentBranch)
		if err != nil || !changed {
			return err
		}
		// Commits counted with the old parent were counted by another rule, so the whole history is counted again.
		return refreshBranchHistory(ctx, tx, client, id, []int64{fork.ID}, lookups.at)
	})
}

// lookUpParent returns a fork's parent and the parent's default branch. The branch is empty for a private
// parent that this installation cannot read, and both are empty when the fork itself cannot be read. When only
// the private parent's read fails, the parent is returned as the fork names it together with that error. Each
// read takes one from the sync's budget, and a private parent is read once per sync.
func (w *Worker) lookUpParent(ctx context.Context, id int64, owner, name string, lookups *parentLookups) (string, string, error) {
	if !lookups.spend() {
		return "", "", errParentLookupsDeferred
	}
	repo, err := w.GitHub.GetRepository(ctx, id, owner, name)
	switch {
	case github.IsKind(err, github.KindNotFound), github.IsKind(err, github.KindForbidden):
		return "", "", nil
	case err != nil:
		return "", "", err
	case repo.Parent == nil || repo.Parent.FullName == "":
		return "", "", nil
	case !repo.Parent.Private:
		return repo.Parent.FullName, repo.Parent.DefaultBranch, nil
	}
	if branch, ok := lookups.parents[repo.Parent.FullName]; ok {
		return repo.Parent.FullName, branch, nil
	}
	parentOwner, parentName, ok := strings.Cut(repo.Parent.FullName, "/")
	if !ok {
		return "", "", nil
	}
	if !lookups.spend() {
		return "", "", errParentLookupsDeferred
	}
	parent, err := w.GitHub.GetRepository(ctx, id, parentOwner, parentName)
	switch {
	case github.IsKind(err, github.KindNotFound), github.IsKind(err, github.KindForbidden):
		lookups.parents[repo.Parent.FullName] = ""
		return repo.Parent.FullName, "", nil
	case err != nil:
		return repo.Parent.FullName, repo.Parent.DefaultBranch, err
	}
	lookups.parents[repo.Parent.FullName] = parent.DefaultBranch
	return repo.Parent.FullName, parent.DefaultBranch, nil
}
