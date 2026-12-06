package publicreport

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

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

// collectEvents reads each target's last 30 days within collectionBudget. A repository the token cannot read is
// skipped, a rate limit is returned for the caller to snooze on, and any other failure aborts the report. When the
// budget runs out the events gathered so far are the report, and scanned lists the repositories it reached.
func collectEvents(ctx context.Context, api github.TokenAPI, targets []target, now time.Time) (events []models.Contribution, scanned []target, err error) {
	since := now.Add(-reportWindow)
	budgetCtx, stop := context.WithTimeout(ctx, collectionBudget)
	defer stop()
	window := models.ContributionWindow{CommitsSince: since, ActivitySince: since, Until: now}
	seen := make(map[string]struct{})
	for _, t := range targets {
		if budgetCtx.Err() != nil {
			break
		}
		scanned = append(scanned, t)
		err := contributions.Collect(budgetCtx, api, t.ID, t.Owner, t.Name, window, models.ContributionCursor{}, contributions.Options{},
			func(page models.ContributionPage) error {
				for _, e := range page.Events {
					// The collector keeps older pull and issue facts; the report covers its window only.
					if _, dup := seen[e.EventID]; dup || e.OccurredAt.Before(since) || !e.OccurredAt.Before(now) {
						continue
					}
					seen[e.EventID] = struct{}{}
					events = append(events, e)
				}
				return nil
			})
		if github.IsKind(err, github.KindNotFound) || github.IsKind(err, github.KindForbidden) {
			continue
		}
		if err != nil && budgetCtx.Err() != nil && ctx.Err() == nil {
			break
		}
		if err != nil {
			return nil, nil, err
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
