package sync

import (
	"context"
	"errors"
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

// maxRemovalChecks bounds per-repository lookups; more candidates go straight to a second listing.
const maxRemovalChecks = 30

// maxSettleChecks bounds lookups from removalSettleAttempt on, so a pass with many candidates can finish.
const maxSettleChecks = 100

// removalSettleAttempt is the first attempt on which a complete listing overrules a lookup that still reports a repository.
const removalSettleAttempt = 4

// removalLookupTimeout bounds one lookup, retries included: a healthy answer takes well under a second,
// and ten seconds keeps a settling pass whose lookups all hang within a few minutes of its 15-minute limit.
const removalLookupTimeout = 10 * time.Second

// maxLookupFailures stops a settling pass's lookups after this many retryable failures in a row.
const maxLookupFailures = 5

// unlistedKeepWindow bounds how long a short listing keeps a repository that it has not listed since.
// A listing that lags a change catches up within minutes; a day leaves room for a failing pass to
// retry, and still lets a deselected repository leave by the next daily pass.
const unlistedKeepWindow = 24 * time.Hour

// confirmRemovals checks each repository the pass did not list and returns the ones it must keep.
// Offset pages can skip a repository that is still installed, so a candidate GitHub does not
// confirm as gone is looked up by ID in a fresh listing and stored if it is there.
func (w *Worker) confirmRemovals(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, attempt int, seen *int, delta *tenancy.RepositorySyncDelta) ([]int64, error) {
	var candidates []tenancy.UnseenRepository
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		candidates, err = tenancy.UnseenRepositories(ctx, tx, id, started)
		return err
	}); err != nil || len(candidates) == 0 {
		return nil, err
	}
	// unresolved maps each candidate the listing decides to whether the lookup reported this installation.
	unresolved := make(map[int64]bool)
	budget, failures := 0, 0
	if len(candidates) <= maxRemovalChecks {
		budget = len(candidates)
	}
	if attempt >= removalSettleAttempt {
		budget = min(len(candidates), maxSettleChecks)
	}
	for i, c := range candidates {
		owner, name, ok := strings.Cut(c.FullName, "/")
		if !ok || i >= budget {
			unresolved[c.ID] = false
			continue
		}
		if failures >= maxLookupFailures {
			unresolved[c.ID] = false
			continue
		}
		inst, err := w.lookupRepositoryInstallation(ctx, owner, name)
		if err == nil || !retryableLookup(err) {
			failures = 0
		}
		switch {
		case err == nil && inst.ID == id:
			unresolved[c.ID] = true
		case err == nil:
			// Now installed through another account.
		case github.IsKind(err, github.KindNotFound):
			// Deleted, or no longer visible to the app.
		case retryableLookup(err):
			if attempt < removalSettleAttempt || ctx.Err() != nil {
				return nil, err
			}
			// From removalSettleAttempt on, a lookup that keeps failing leaves the repository to the listing.
			unresolved[c.ID] = false
			failures++
			if github.IsKind(err, github.KindRateLimited) {
				failures = maxLookupFailures
			}
		default:
			// 401, 403, another 4xx, a refused redirect or an unreadable answer: the listing decides.
			unresolved[c.ID] = false
		}
	}
	// A lookup by name can miss a renamed repository whose old name is reused, so the listing runs for every candidate.
	// It runs with a fresh token, so a token minted before a repository change cannot shorten it.
	w.GitHub.ForgetInstallation(id)
	pending := make(map[int64]struct{}, len(candidates))
	for _, c := range candidates {
		pending[c.ID] = struct{}{}
	}
	found := make(map[int64]struct{})
	// Match every candidate by stable repository ID, so a renamed repository keeps its row under the new name.
	complete, err := w.GitHub.ListInstallationRepositories(ctx, id, func(page []models.Repository) error {
		matched := make([]models.Repository, 0)
		for _, r := range page {
			if _, ok := pending[r.ID]; ok {
				matched = append(matched, r)
				found[r.ID] = struct{}{}
			}
		}
		if len(matched) == 0 {
			return nil
		}
		return w.persistPage(ctx, conn, id, client, started, seen, delta, matched)
	})
	if err != nil {
		return nil, err
	}
	// GitHub's documentation does not say what the lookup returns for a repository deselected from an
	// installation. A repository the lookup still reports but a complete listing omits fails the first
	// attempts, so a lagging listing can catch up; from removalSettleAttempt on the listing decides.
	// A short listing keeps a repository the lookup reports, and from removalSettleAttempt on any
	// unlisted one, but only within unlistedKeepWindow of its last listing. Before that attempt, an
	// unlisted repository the lookup did not report fails the pass.
	var keep []int64
	disagree, unconfirmed := 0, 0
	for _, c := range candidates {
		reported, open := unresolved[c.ID]
		if _, ok := found[c.ID]; ok || !open {
			continue
		}
		switch {
		case complete && reported:
			disagree++
		case complete:
		case started.Sub(c.SyncedAt) >= unlistedKeepWindow:
			// Unlisted for too long: the listing's shortfall no longer holds it.
		case reported || attempt >= removalSettleAttempt:
			keep = append(keep, c.ID)
		default:
			unconfirmed++
		}
	}
	if unconfirmed > 0 {
		w.log().WarnContext(ctx, "repository removals unconfirmed by a short listing", "installation_id", id, "unconfirmed", unconfirmed)
		return nil, &github.APIError{Operation: "confirm repository removals", Kind: github.KindTransient, Message: "repository list shorter than its total"}
	}
	if disagree > 0 {
		w.log().WarnContext(ctx, "repository lookup and listing disagree", "installation_id", id, "repositories", disagree, "attempt", attempt)
		if attempt < removalSettleAttempt {
			return nil, &github.APIError{Operation: "confirm repository removals", Kind: github.KindTransient, Message: "repository lookup and listing disagree"}
		}
	}
	if len(keep) > 0 {
		w.log().WarnContext(ctx, "repository sync kept unconfirmed removals", "installation_id", id, "kept", len(keep))
	}
	return keep, nil
}

// lookupRepositoryInstallation looks up which installation a repository belongs to within the lookup timeout.
func (w *Worker) lookupRepositoryInstallation(ctx context.Context, owner, name string) (*models.Installation, error) {
	timeout := w.LookupTimeout
	if timeout <= 0 {
		timeout = removalLookupTimeout
	}
	lookupCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return w.GitHub.GetRepositoryInstallation(lookupCtx, owner, name)
}

// retryableLookup reports a lookup failure that a later attempt can resolve, such as a network error or a rate limit.
func retryableLookup(err error) bool {
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) {
		return true
	}
	switch apiErr.Kind {
	case github.KindRateLimited:
		return true
	case github.KindTransient:
		return !errors.Is(err, github.ErrRedirectRefused)
	default:
		return false
	}
}
