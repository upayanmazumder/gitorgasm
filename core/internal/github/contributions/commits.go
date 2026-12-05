package contributions

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// listCommits uses repos/list-commits on the default branch; 409 means empty. A fork with an
// accessible parent lists only commits ahead of the parent through repos/compare-commits-with-basehead.
func (p *contributionPass) listCommits(ctx context.Context) error {
	since := p.window.CommitsSince
	if p.state.CommitRefresh {
		since = p.floor
	}
	compare := p.window.ForkCompare
	operation := "repos/list-commits"
	path := p.cursor.Next
	if path == "" {
		if compare != nil {
			path = p.comparePath(1)
		} else {
			q := url.Values{"per_page": {"100"}, "since": {sinceParam(since)}, "until": {p.window.Until.UTC().Format(time.RFC3339)}}
			path = p.base + "/commits?" + q.Encode()
		}
	}
	if compare != nil {
		operation = "repos/compare-commits-with-basehead"
		since = p.window.CommitsSince
	}
	pagePath := path
	var saved []models.ContributionCommit
	var savedNext string
	if p.state.Parent != nil {
		saved, savedNext = p.state.Parent.Commits, p.state.Parent.Next
	}
	pages := contributionParentPages[models.ContributionCommit]
	if compare != nil {
		pages = p.comparePages
	}
	err := pages(ctx, p.client, p.installationID, path, operation, saved, savedNext, func(commits []models.ContributionCommit, next string) (bool, error) {
		p.cursor.Next = pagePath
		p.state.Parent = &parentPage{Commits: commits, Next: next}
		start, err := resumeIndex(commits, p.cursor, func(c models.ContributionCommit) string { return c.SHA })
		if err != nil {
			return false, err
		}
		if err := p.loadCommitFacts(ctx, commits[start:], since); err != nil {
			return false, err
		}
		for _, commit := range commits[start:] {
			if p.cursor.ItemID != commit.SHA || p.cursor.NestedStep == "" {
				p.resetItem()
				p.cursor.ItemID = commit.SHA
			}
			if err := p.collectCommit(ctx, commit, since); err != nil {
				return false, err
			}
		}
		if next != "" {
			p.cursor.Next, p.cursor.ItemID = next, ""
			p.state.Parent = nil
			p.resetItem()
			pagePath = next
			return false, p.checkpoint(nil, nil, nil, nil)
		}
		return true, p.finishCommits()
	})
	if hasStatus(err, http.StatusConflict, "repos/list-commits") ||
		hasStatus(err, http.StatusNotFound, "repos/compare-commits-with-basehead") ||
		hasStatus(err, http.StatusUnprocessableEntity, "repos/compare-commits-with-basehead") {
		return p.finishCommits()
	}
	return err
}

const comparePageSize = 100

func (p *contributionPass) comparePath(page int) string {
	c := p.window.ForkCompare
	return p.base + "/compare/" + url.PathEscape(c.Base) + "..." + url.PathEscape(c.Head) +
		"?per_page=" + strconv.Itoa(comparePageSize) + "&page=" + strconv.Itoa(page)
}

// comparePages pages a compare response by page number; a short page is the last one.
func (p *contributionPass) comparePages(ctx context.Context, c *github.Client, installationID int64, path, operation string, saved []models.ContributionCommit, savedNext string, visit func([]models.ContributionCommit, string) (bool, error)) error {
	if saved != nil {
		stop, err := visit(saved, savedNext)
		if err != nil || stop {
			return err
		}
		path = savedNext
	}
	for path != "" {
		u, err := url.Parse(path)
		if err != nil {
			return fmt.Errorf("github %s: invalid page", operation)
		}
		page, err := strconv.Atoi(u.Query().Get("page"))
		if err != nil || page < 1 {
			return fmt.Errorf("github %s: invalid page", operation)
		}
		var body struct {
			Commits []models.ContributionCommit `json:"commits"`
		}
		if _, err := c.GetInstallationPage(ctx, installationID, path, operation, &body); err != nil {
			return err
		}
		if body.Commits == nil {
			body.Commits = []models.ContributionCommit{}
		}
		next := ""
		if len(body.Commits) >= comparePageSize {
			next = p.comparePath(page + 1)
		}
		stop, err := visit(body.Commits, next)
		if err != nil || stop {
			return err
		}
		path = next
	}
	return nil
}

func (p *contributionPass) finishCommits() error {
	refresh := p.state.CommitRefresh
	var scopes []string
	if p.scope == "commits" && !p.window.CommitsSince.After(p.floor) {
		scopes = []string{"commits"}
	}
	p.state = nestedState{}
	if p.scope != "" {
		p.cursor = models.ContributionCursor{Phase: models.PhaseDone}
	} else if refresh {
		p.cursor = models.ContributionCursor{Phase: models.PhaseIssues}
	} else {
		p.cursor = models.ContributionCursor{Phase: models.PhasePulls}
	}
	return p.checkpoint(nil, nil, scopes, nil)
}

func (p *contributionPass) startCommitRefresh(ctx context.Context) error {
	p.state = nestedState{CommitRefresh: true}
	p.cursor = models.ContributionCursor{Phase: models.PhasePulls}
	if err := p.checkpoint(nil, nil, nil, nil); err != nil {
		return err
	}
	return p.listCommits(ctx)
}

// collectCommit reads immutable statistics separately from mutable pull request associations.
// loadCommitFacts answers both for most commits. A commit it could not answer completely uses
// repos/get-commit and every page of repos/list-pull-requests-associated-with-commit.
func (p *contributionPass) collectCommit(ctx context.Context, commit models.ContributionCommit, since time.Time) error {
	if p.state.Commit != nil {
		commit = *p.state.Commit
	}
	if commit.SHA == "" {
		return fmt.Errorf("github commits: missing SHA")
	}
	// GitHub can return an empty author object when no account can be attributed.
	if commit.Author == nil || commit.Author.ID <= 0 || commit.Author.Login == "" {
		p.resetItem()
		return p.checkpoint(nil, nil, nil, nil)
	}
	if commit.Commit.Committer == nil || commit.Commit.Committer.Date.IsZero() {
		return fmt.Errorf("github commits: missing committer date")
	}
	if commit.Commit.Committer.Date.Before(since) || !commit.Commit.Committer.Date.Before(p.window.Until) {
		p.resetItem()
		return p.checkpoint(nil, nil, nil, nil)
	}
	if p.cursor.NestedStep == "" || p.cursor.NestedStep == "detail" {
		p.state.Commit = &commit
		detail, known := p.cache[commit.SHA]
		if known {
			commitDetailMemoryHit.Inc()
		} else if p.options.CommitDetail != nil {
			var err error
			detail, known, err = p.options.CommitDetail(ctx, commit.SHA)
			if err != nil {
				return err
			}
			if known {
				commitDetailDurableHit.Inc()
			}
		}
		fact, answered := p.facts[commit.SHA]
		var details []models.ContributionCommitDetail
		if !known {
			commitDetailCacheMiss.Inc()
			if answered {
				detail = fact.Detail
			} else {
				var response models.ContributionCommit
				if _, err := p.client.GetInstallationPage(ctx, p.installationID, p.base+"/commits/"+url.PathEscape(commit.SHA), "repos/get-commit", &response); err != nil {
					return err
				}
				if response.SHA != commit.SHA || response.Stats == nil || response.Stats.Additions == nil || response.Stats.Deletions == nil {
					return fmt.Errorf("github commits: missing immutable statistics")
				}
				detail = models.ContributionCommitDetail{SHA: commit.SHA, Additions: *response.Stats.Additions, Deletions: *response.Stats.Deletions}
			}
			details = []models.ContributionCommitDetail{detail}
		}
		if !validCommitDetail(commit.SHA, &detail) {
			return fmt.Errorf("github commits: invalid immutable statistics")
		}
		p.cache[commit.SHA] = detail
		if answered && (fact.Merged || fact.Complete) {
			// One checkpoint carries the event and any new statistics. A merged pull request
			// ends the REST list early because no later page can change the flag.
			if err := p.finishCommit(commit, detail, fact.Merged, details, since); err != nil {
				return err
			}
			commitAssociationGraphQL.Inc()
			return nil
		}
		p.state.Detail = &detail
		p.cursor.NestedStep = "commit_associations"
		p.cursor.NestedURL = p.base + "/commits/" + url.PathEscape(commit.SHA) + "/pulls?per_page=100"
		if err := p.checkpoint(nil, details, nil, nil); err != nil {
			return err
		}
	} else if p.cursor.NestedStep == "commit_associations" && validCommitDetail(commit.SHA, p.state.Detail) {
		// Keep checkpointed stats available if this pass refreshes the commit again.
		p.cache[commit.SHA] = *p.state.Detail
	}
	if p.cursor.NestedStep != "commit_associations" || p.state.Detail == nil || p.cursor.NestedURL == "" {
		return fmt.Errorf("github commits: incomplete association checkpoint")
	}
	return contributionPages(ctx, p.client, p.installationID, p.cursor.NestedURL, "repos/list-pull-requests-associated-with-commit", func(pulls []models.ContributionPull, next string) (bool, error) {
		for _, pull := range pulls {
			if pull.ID <= 0 || pull.Number <= 0 {
				return false, fmt.Errorf("github commit associations: missing pull identity")
			}
			if pull.MergedAt != nil && pull.MergedAt.Before(p.window.Until) {
				p.state.Merged = true
			}
		}
		if next != "" {
			p.cursor.NestedURL = next
			return false, p.checkpoint(nil, nil, nil, nil)
		}
		if err := p.finishCommit(commit, *p.state.Detail, p.state.Merged, nil, since); err != nil {
			return false, err
		}
		commitAssociationREST.Inc()
		return false, nil
	})
}

// finishCommit emits the commit event once its statistics and merge state are final.
// Immutable statistics that were not stored before share the checkpoint with the event.
func (p *contributionPass) finishCommit(commit models.ContributionCommit, detail models.ContributionCommitDetail, merged bool, details []models.ContributionCommitDetail, since time.Time) error {
	metadata := models.ContributionMetadata{IsInMergedPR: merged, Additions: &detail.Additions, Deletions: &detail.Deletions}
	var events []models.Contribution
	if err := p.add(&events, since, "commit", commit.SHA, "commits", commit.Author, commit.Commit.Committer.Date, metadata); err != nil {
		return err
	}
	p.resetItem()
	if err := p.checkpoint(events, details, nil, nil); err != nil {
		return err
	}
	p.recordCommitProcessed()
	return nil
}

func validCommitDetail(sha string, detail *models.ContributionCommitDetail) bool {
	return detail != nil && detail.SHA == sha && detail.Additions >= 0 && detail.Deletions >= 0
}
