package sync

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

// maxMoveChecks bounds one pass's ownership lookups; a repository past it stays with its holder until a later pass.
// A holder of this installation's own account needs no lookup and does not count.
const maxMoveChecks = 100

// moveChecks counts the ownership lookups of one pass.
type moveChecks struct {
	attempt  int
	done     int
	failures int
	stopped  bool
}

// newMoveChecks starts the lookup budget of a pass that River runs as the given attempt.
func newMoveChecks(attempt int) *moveChecks { return &moveChecks{attempt: attempt} }

// confirmMoves drops from page every repository another installation holds unless its holder belongs to this
// installation's account or GitHub confirms that it now belongs to that account, and returns the rest with the
// confirmed rows and their holders. The lookups run outside any transaction; the write releases only those rows,
// and only from that holder.
func (w *Worker) confirmMoves(ctx context.Context, conn *pgxpool.Conn, id int64, page []models.Repository, checks *moveChecks) ([]models.Repository, []tenancy.HeldRepository, error) {
	ids := make([]int64, len(page))
	for i, r := range page {
		ids[i] = r.ID
	}
	var held []tenancy.HeldRepository
	var account int64
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		held, err = tenancy.RepositoriesHeldElsewhere(ctx, tx, id, ids)
		if err != nil || len(held) == 0 {
			return err
		}
		account, err = tenancy.InstallationAccount(ctx, tx, id)
		return err
	}); err != nil || len(held) == 0 {
		return page, nil, err
	}
	listed := make(map[int64]models.Repository, len(page))
	for _, r := range page {
		listed[r.ID] = r
	}
	confirmed := make([]tenancy.HeldRepository, 0, len(held))
	drop := make(map[int64]struct{}, len(held))
	for _, h := range held {
		if h.SameAccount {
			// An earlier installation of the same account, for example before a reinstall, passes its rows on.
			confirmed = append(confirmed, h)
			continue
		}
		ok, err := w.confirmMove(ctx, id, account, listed[h.RepositoryID], checks)
		if err != nil {
			return nil, nil, err
		}
		if ok {
			confirmed = append(confirmed, h)
		} else {
			drop[h.RepositoryID] = struct{}{}
		}
	}
	if len(drop) == 0 {
		return page, confirmed, nil
	}
	kept := make([]models.Repository, 0, len(page)-len(drop))
	for _, r := range page {
		if _, ok := drop[r.ID]; !ok {
			kept = append(kept, r)
		}
	}
	return kept, confirmed, nil
}

// confirmMove asks GitHub with this installation's token whether the listed repository is now this installation's.
// Only the same repository ID owned by account confirms it; another ID, another owner or a 404 does not.
// A retryable failure fails the pass before removalSettleAttempt and leaves the row with its holder afterwards.
func (w *Worker) confirmMove(ctx context.Context, id, account int64, r models.Repository, checks *moveChecks) (bool, error) {
	if checks.stopped {
		return false, nil
	}
	if checks.done >= maxMoveChecks {
		checks.stopped = true
		w.log().WarnContext(ctx, "repository move lookups reached the limit", "installation_id", id, "checked", checks.done)
		return false, nil
	}
	owner, name, ok := strings.Cut(r.FullName, "/")
	if !ok || r.ID <= 0 || account <= 0 {
		return false, nil
	}
	checks.done++
	timeout := w.LookupTimeout
	if timeout <= 0 {
		timeout = removalLookupTimeout
	}
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	got, err := w.GitHub.GetRepository(lookupCtx, id, owner, name)
	cancel()
	switch {
	case err == nil:
		checks.failures = 0
		return got.ID == r.ID && got.Owner.ID == account, nil
	case retryableLookup(err):
		if checks.attempt < removalSettleAttempt || ctx.Err() != nil {
			return false, err
		}
		checks.failures++
		if github.IsKind(err, github.KindRateLimited) || checks.failures >= maxLookupFailures {
			checks.stopped = true
			w.log().WarnContext(ctx, "repository move lookups stopped after failures", "installation_id", id, "checked", checks.done)
		}
		return false, nil
	default:
		// A 404, 401, 403, another 4xx, a refused redirect or an unreadable answer does not confirm the move.
		checks.failures = 0
		return false, nil
	}
}
