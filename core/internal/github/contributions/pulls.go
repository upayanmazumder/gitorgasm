package contributions

import (
	"context"
	"net/url"
	"strings"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// listPulls selects updated objects with pulls/list, then reads pulls/get.
func (p *contributionPass) listPulls(ctx context.Context) error {
	if p.state.CommitRefresh {
		return p.listCommits(ctx)
	}
	q := url.Values{"state": {"all"}, "sort": {"updated"}, "direction": {"desc"}, "per_page": {"100"}}
	path := p.cursor.Next
	if path == "" {
		path = p.base + "/pulls?" + q.Encode()
	}
	pagePath := path
	var saved []models.ContributionPull
	var savedNext string
	if p.state.Parent != nil {
		saved, savedNext = p.state.Parent.Pulls, p.state.Parent.Next
	}
	return contributionParentPages(ctx, p.api, path, "pulls/list", saved, savedNext, func(pulls []models.ContributionPull, next string) (bool, error) {
		p.cursor.Next = pagePath
		p.state.Parent = &parentPage{Pulls: pulls, Next: next}
		start, err := resumeIndex(pulls, p.cursor, func(v models.ContributionPull) string { return number(v.Number) })
		if err != nil {
			return false, err
		}
		stop := false
		for _, pull := range pulls[start:] {
			if pull.ID <= 0 || pull.Number <= 0 || pull.UpdatedAt.IsZero() {
				return false, invalidf("github pulls: missing identity or timestamp")
			}
			if pull.UpdatedAt.Before(p.window.ActivitySince) {
				stop = true
				break
			}
			if p.cursor.ItemID != number(pull.Number) || p.cursor.NestedStep == "" {
				p.resetItem()
				p.cursor.ItemID = number(pull.Number)
			}
			if err := p.collectPull(ctx, pull.Number); err != nil {
				return false, err
			}
		}
		if next != "" && !stop {
			p.cursor.Next, p.cursor.ItemID = next, ""
			p.state.Parent = nil
			p.resetItem()
			pagePath = next
			return false, p.checkpoint(nil, nil, nil, nil)
		}
		if p.state.RefreshCommits {
			return true, p.startCommitRefresh(ctx)
		}
		return true, p.advance(models.PhaseIssues)
	})
}

// collectPull credits opens, merges and unmerged closure to the PR author.
func (p *contributionPass) collectPull(ctx context.Context, id int64) error {
	if p.cursor.NestedStep == "" || p.cursor.NestedStep == "detail" {
		var pull models.ContributionPull
		if _, err := p.api.GetPage(ctx, p.base+"/pulls/"+number(id), "pulls/get", &pull); err != nil {
			return err
		}
		if p.scope != "" && (pull.Base == nil || pull.Base.Repo == nil || pull.Base.Repo.ID <= 0) {
			// An answer without base.repo does not show whose pull request it is, so the source keeps its events.
			return &RepositoryReassignedError{Scope: "pull:" + number(id)}
		}
		if pull.Base != nil && pull.Base.Repo != nil && pull.Base.Repo.ID > 0 && pull.Base.Repo.ID != p.repoID {
			// GitHub stops redirecting an old name once another repository takes it, so the answer is that repository's.
			return &RepositoryReassignedError{Scope: "pull:" + number(id), RepositoryID: pull.Base.Repo.ID}
		}
		if pull.ID <= 0 || pull.Number != id || pull.CreatedAt.IsZero() || pull.UpdatedAt.IsZero() || (pull.State != "open" && pull.State != "closed") {
			return invalidf("github pulls: invalid detail")
		}
		if pull.State == "closed" && pull.ClosedAt == nil {
			return invalidf("github pulls: missing closure timestamp")
		}
		p.state.Pull = &pull
		p.state.RefreshCommits = p.state.RefreshCommits || pull.MergedAt != nil
		p.cursor.NestedStep = "reviews"
		p.cursor.NestedURL = p.base + "/pulls/" + number(id) + "/reviews?per_page=100"
		if err := p.checkpoint(nil, nil, nil, nil); err != nil {
			return err
		}
	}
	if p.state.Pull == nil {
		return checkpointf("github pulls: missing durable detail")
	}
	if p.cursor.NestedStep == "reviews" {
		if p.cursor.NestedURL == "" {
			return checkpointf("github pulls: missing review checkpoint")
		}
		if err := contributionPages(ctx, p.api, p.cursor.NestedURL, "pulls/list-reviews", func(reviews []models.ContributionReview, next string) (bool, error) {
			var events []models.Contribution
			for _, review := range reviews {
				state := strings.ToLower(review.State)
				if review.SubmittedAt == nil || review.User == nil || state == "pending" || state == "dismissed" {
					continue
				}
				if review.ID <= 0 || review.SubmittedAt.IsZero() {
					return false, invalidf("github reviews: missing submitted identity")
				}
				metadata := models.ContributionMetadata{State: state, IsSelfReview: p.state.Pull.User != nil && p.state.Pull.User.ID == review.User.ID}
				if err := p.add(&events, p.floor, "review", number(review.ID), "pull:"+number(id), review.User, *review.SubmittedAt, metadata); err != nil {
					return false, err
				}
			}
			if next != "" {
				p.cursor.NestedURL = next
			} else {
				p.cursor.NestedStep = "timeline"
				p.cursor.NestedURL = p.base + "/issues/" + number(id) + "/timeline?per_page=100"
			}
			return false, p.checkpoint(events, nil, nil, nil)
		}); err != nil {
			return err
		}
	}
	if p.cursor.NestedStep != "timeline" {
		return checkpointf("github pulls: invalid nested step")
	}
	return p.timeline(ctx, id, true)
}

func (p *contributionPass) finishPull(id int64) error {
	pull := p.state.Pull
	metadata := models.ContributionMetadata{HasLinkedIssue: p.state.HasLinkedIssue, HasLinkedPR: p.state.HasLinkedPR,
		IsSelfMerge: pull.User != nil && pull.MergedBy != nil && pull.User.ID == pull.MergedBy.ID}
	scope := "pull:" + number(id)
	var events []models.Contribution
	if err := p.add(&events, p.floor, "pr_open", number(pull.ID), scope, pull.User, pull.CreatedAt, metadata); err != nil {
		return err
	}
	if pull.MergedAt != nil {
		if err := p.add(&events, p.floor, "pr_merge", number(pull.ID), scope, pull.User, *pull.MergedAt, metadata); err != nil {
			return err
		}
	} else if pull.State == "closed" && pull.ClosedAt != nil {
		if err := p.add(&events, p.floor, "pr_close_no_merge", number(pull.ID), scope, pull.User, *pull.ClosedAt, metadata); err != nil {
			return err
		}
	}
	scopes := []string{scope}
	if pull.Base != nil && pull.Base.Repo != nil && pull.Base.Repo.ID == p.repoID {
		// Issues and pull requests share one number sequence, so an issue scope with this number is the same object's retired alias.
		scopes = append(scopes, "issue:"+number(id))
	}
	p.resetItem()
	return p.checkpoint(events, nil, scopes, nil)
}
