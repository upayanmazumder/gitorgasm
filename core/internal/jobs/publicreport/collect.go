package publicreport

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// target is one repository whose activity the report collects.
type target struct {
	ID       int64
	FullName string
	Owner    string
	Name     string
}

// collectionTargets picks the most recently pushed active repositories. GitHub lists them pushed-desc.
func collectionTargets(repositories []models.Repository, now time.Time) []target {
	since := now.Add(-reportWindow)
	var targets []target
	for _, r := range repositories {
		if len(targets) == publicReportRepoLimit {
			break
		}
		owner, name, ok := strings.Cut(r.FullName, "/")
		if !ok || r.Private || r.Fork || r.Archived || r.PushedAt == nil || r.PushedAt.Before(since) {
			continue
		}
		targets = append(targets, target{ID: r.ID, FullName: r.FullName, Owner: owner, Name: name})
	}
	return targets
}

// collectEvents reads each target's last 30 days, a few repositories at a time. Cost is bounded by GitHub
// requests, not time: the report shares one request budget and no repository may spend more than its share, so a
// huge repository cannot starve the rest. A repository that reaches its share keeps what it gathered and is left
// out of scanned. A repository the token cannot read is skipped, a rate limit is returned for the caller to
// snooze on, and any other failure aborts the report.
func collectEvents(ctx context.Context, api github.TokenAPI, targets []target, now time.Time) (events []models.Contribution, scanned []target, err error) {
	since := now.Add(-reportWindow)
	window := models.ContributionWindow{CommitsSince: since, ActivitySince: since, Until: now}
	budget := &requestBudget{limit: reportRequestBudget}
	results := make([]repositoryResult, len(targets))

	// A safety net behind the request budget: slow responses must still leave time to score inside the job timeout.
	deadlineCtx, stop := context.WithTimeout(ctx, collectionDeadline)
	defer stop()
	group, groupCtx := errgroup.WithContext(deadlineCtx)
	group.SetLimit(collectConcurrency)
	for i, t := range targets {
		group.Go(func() error {
			if budget.exhausted() || deadlineCtx.Err() != nil {
				return nil //nolint:nilerr // the deadline ended collection; unstarted repositories are simply left out
			}
			metered := &meteredAPI{api: api, report: budget, allowance: repositoryRequestAllowance}
			var found []models.Contribution
			err := contributions.Collect(groupCtx, metered, t.ID, t.Owner, t.Name, window, models.ContributionCursor{}, contributions.Options{WindowedComments: true},
				func(page models.ContributionPage) error {
					found = append(found, page.Events...)
					return nil
				})
			switch {
			case err == nil:
				results[i] = repositoryResult{events: found, complete: true}
			case errors.Is(err, errRequestBudget), deadlineCtx.Err() != nil && ctx.Err() == nil:
				results[i] = repositoryResult{events: found}
			case github.IsKind(err, github.KindNotFound), github.IsKind(err, github.KindForbidden):
			default:
				return err
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}

	seen := make(map[string]struct{})
	for i, r := range results {
		if r.complete {
			scanned = append(scanned, targets[i])
		}
		for _, e := range r.events {
			// The collector keeps older pull and issue facts; the report covers its window only.
			if _, dup := seen[e.EventID]; dup || e.OccurredAt.Before(since) || !e.OccurredAt.Before(now) {
				continue
			}
			seen[e.EventID] = struct{}{}
			events = append(events, e)
		}
	}
	// The scorer reads the stored order: time, repository, event.
	slices.SortFunc(events, func(a, b models.Contribution) int {
		if c := a.OccurredAt.Compare(b.OccurredAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.RepositoryID, b.RepositoryID); c != 0 {
			return c
		}
		return cmp.Compare(a.EventID, b.EventID)
	})
	return events, scanned, nil
}

// repositoryResult is what one repository gave: complete when its whole window was read.
type repositoryResult struct {
	events   []models.Contribution
	complete bool
}
