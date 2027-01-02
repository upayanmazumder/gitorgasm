package contributions

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// startIssueInventory lists every issue by creation so stored issues that GitHub no longer lists are found
// whatever their update time; a deleted issue may never have sent a webhook. An older worker that resumes
// this checkpoint reads the listing as the issue list, which only repeats in-window issues.
func (p *contributionPass) startIssueInventory(ctx context.Context) error {
	stored, err := p.options.StoredIssues(ctx)
	if err != nil {
		return err
	}
	if len(stored) == 0 {
		return p.advance(models.PhaseComments)
	}
	q := url.Values{"state": {"all"}, "sort": {"created"}, "direction": {"asc"}, "per_page": {"100"}}
	p.state = nestedState{IssueInventory: true, UnseenIssues: stored}
	p.cursor = models.ContributionCursor{Phase: models.PhaseIssues, Next: p.base + "/issues?" + q.Encode()}
	return p.checkpoint(nil, nil, nil, nil)
}

// issueInventory uses issues/list-for-repo. A listed issue is not deleted; an unlisted one may only have
// moved to another page, so it is read on its own before anything is retired.
func (p *contributionPass) issueInventory(ctx context.Context) error {
	return contributionPages(ctx, p.api, p.cursor.Next, "issues/list-for-repo", func(issues []models.ContributionIssue, next string) (bool, error) {
		listed := make(map[int64]bool, len(issues))
		for _, issue := range issues {
			if issue.Number <= 0 {
				return false, invalidf("github issues: missing identity")
			}
			// A pull request stored as an issue stays unseen, so its own read moves it to the pull source.
			if issue.PullRequest == nil {
				listed[issue.Number] = true
			}
		}
		p.state.UnseenIssues = slices.DeleteFunc(p.state.UnseenIssues, func(n int64) bool { return listed[n] })
		if next != "" {
			p.cursor.Next = next
			return false, p.checkpoint(nil, nil, nil, nil)
		}
		scopes := make([]string, len(p.state.UnseenIssues))
		for i, n := range p.state.UnseenIssues {
			scopes[i] = "issue:" + number(n)
		}
		p.state = nestedState{}
		p.cursor = models.ContributionCursor{Phase: models.PhaseComments}
		state, err := json.Marshal(p.state)
		if err != nil {
			return false, err
		}
		p.cursor.NestedState = state
		return true, p.emit(models.ContributionPage{Next: p.cursor, RevalidateScopes: scopes, UnlistedIssues: scopes})
	})
}
