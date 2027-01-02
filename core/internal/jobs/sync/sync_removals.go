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
// They run once per attempt, with the App's own token, and only for candidates a short listing left open.
const maxSettleChecks = 500

// removalSettleAttempt is the first attempt on which a complete listing overrules a lookup that still reports a repository.
const removalSettleAttempt = 4

// removalLookupTimeout bounds one lookup, retries included: a healthy answer takes well under a second,
// and ten seconds keeps a settling pass whose lookups all hang within a few minutes of its 15-minute limit.
const removalLookupTimeout = 10 * time.Second

// settleLookupTime bounds a settling pass's lookups together, well inside the job's 15-minute limit.
const settleLookupTime = 5 * time.Minute

// maxLookupFailures stops a settling pass's lookups after this many retryable failures in a row.
const maxLookupFailures = 5

// unlistedKeepWindow bounds how long a short listing keeps a repository that it has not listed since.
// A listing that lags a change catches up within minutes; a day leaves room for a failing pass to
// retry, and still lets a deselected repository leave by the next daily pass.
const unlistedKeepWindow = 24 * time.Hour

// confirmRemovals checks each repository the pass did not list and returns the ones it must keep.
// Offset pages can skip a repository that is still installed, so a candidate GitHub does not
// confirm as gone is looked up by ID in a fresh listing and stored if it is there.
func (w *Worker) confirmRemovals(ctx context.Context, conn *pgxpool.Conn, id int64, client *river.Client[pgx.Tx], started time.Time, attempt int, seen *int, delta *tenancy.RepositorySyncDelta, checks *moveChecks, lookups *parentLookups) ([]int64, error) {
	var candidates []tenancy.UnseenRepository
	if err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		var err error
		candidates, err = tenancy.UnseenRepositories(ctx, tx, id, started)
		return err
	}); err != nil || len(candidates) == 0 {
		return nil, err
	}
	settling := attempt >= removalSettleAttempt
	// unresolved maps each candidate the listing decides to whether the lookup reported this installation;
	// a candidate the lookup confirmed as gone has no entry.
	unresolved := make(map[int64]bool, len(candidates))
	for _, c := range candidates {
		unresolved[c.ID] = false
	}
	// Before removalSettleAttempt, a few candidates are looked up ahead of the listing, and a lookup
	// that fails retryably fails the pass.
	if !settling && len(candidates) <= maxRemovalChecks {
		if _, err := w.lookUpCandidates(ctx, id, candidates, len(candidates), false, unresolved); err != nil {
			return nil, err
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
		return w.persistPage(ctx, conn, id, client, started, seen, delta, checks, lookups, matched)
	})
	if err != nil {
		return nil, err
	}
	// From removalSettleAttempt on, a short listing leaves the candidates it did not list to one
	// lookup each, up to maxSettleChecks; those confirmed as gone are hidden.
	if settling && !complete {
		open := make([]tenancy.UnseenRepository, 0, len(candidates))
		for _, c := range candidates {
			if _, ok := found[c.ID]; !ok {
				open = append(open, c)
			}
		}
		checked, err := w.lookUpCandidates(ctx, id, open, maxSettleChecks, true, unresolved)
		if err != nil {
			return nil, err
		}
		if checked < len(open) {
			w.log().WarnContext(ctx, "repository removal lookups stopped early", "installation_id", id, "checked", checked, "open", len(open))
		}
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

// lookUpCandidates looks up at most limit candidates by name and records each result in unresolved:
// gone (404 or another installation) removes the entry, and this installation marks it reported.
// A retryable failure fails the call unless tolerate is set; then the listing decides that candidate,
// and maxLookupFailures failures in a row, a rate limit or settleLookupTime stop the lookups. It returns how many ran.
func (w *Worker) lookUpCandidates(ctx context.Context, id int64, candidates []tenancy.UnseenRepository, limit int, tolerate bool, unresolved map[int64]bool) (int, error) {
	checked, failures := 0, 0
	deadline := time.Now().Add(settleLookupTime)
	for _, c := range candidates {
		if checked >= limit || failures >= maxLookupFailures || (tolerate && time.Now().After(deadline)) {
			break
		}
		owner, name, ok := strings.Cut(c.FullName, "/")
		if !ok {
			continue
		}
		checked++
		inst, err := w.lookupRepositoryInstallation(ctx, owner, name)
		switch {
		case err == nil && inst.ID == id:
			unresolved[c.ID] = true
		case err == nil:
			// Now installed through another account.
			delete(unresolved, c.ID)
		case github.IsKind(err, github.KindNotFound):
			// Deleted, or no longer visible to the app.
			delete(unresolved, c.ID)
		case retryableLookup(err):
			if !tolerate || ctx.Err() != nil {
				return checked, err
			}
			failures++
			if github.IsKind(err, github.KindRateLimited) {
				failures = maxLookupFailures
			}
			continue
		}
		// 401, 403, another 4xx, a refused redirect or an unreadable answer leave the entry to the listing.
		failures = 0
	}
	return checked, nil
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
