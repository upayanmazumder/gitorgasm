package contributions

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// listCommits uses repos/list-commits on the default branch; in a full pass a first-page 409 that says the
// repository is empty ends the phase. A fork with an accessible parent lists only commits ahead of the parent
// through repos/compare-commits-with-basehead; a full pass or a pull request's commit refresh keeps the published
// commits when the comparison is refused or has no commits array, and leaves them to the repository's commits
// source. A fork whose parent cannot be read lists its own branch and counts only its own merged pull requests.
func (p *contributionPass) listCommits(ctx context.Context) error {
	since := p.window.CommitsSince
	if p.state.CommitRefresh {
		since = p.floor
	}
	compare := p.window.ForkCompare
	operation := "repos/list-commits"
	if p.cursor.Next != "" && !p.commitsPathMatches(p.cursor.Next) {
		if err := p.restartCommits(); err != nil {
			return err
		}
	}
	path := p.cursor.Next
	fresh := path == ""
	if path == "" {
		if compare != nil {
			path = p.comparePath(1)
		} else {
			q := url.Values{"per_page": {"100"}, "since": {sinceParam(since)}, "until": {p.window.Until.UTC().Format(time.RFC3339)}}
			if own := p.window.ForkOwnCommits; own != nil {
				// The branch names the listing, so a checkpoint of another listing is never resumed as this one.
				q.Set("sha", own.Branch)
			}
			path = p.base + "/commits?" + q.Encode()
		}
	}
	if compare != nil {
		operation = "repos/compare-commits-with-basehead"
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
	err := pages(ctx, p.api, path, operation, saved, savedNext, func(commits []models.ContributionCommit, next string) (bool, error) {
		fresh = false
		p.cursor.Next = pagePath
		p.state.Parent = &parentPage{Commits: commits, Next: next}
		start, err := resumeIndex(commits, p.cursor, func(c models.ContributionCommit) string { return c.SHA })
		if err != nil {
			return false, err
		}
		if err := p.loadCommitFacts(ctx, commits[start:], since); err != nil {
			return false, err
		}
		if err := p.loadStoredDetails(ctx, commits[start:], since); err != nil {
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
	// Only a full pass may read an empty repository as no commits; a source run returns it so its published commits stay.
	if p.scope == "" && fresh && emptyRepository(err) {
		return p.finishCommits()
	}
	// A full pass, or a pull request's commit refresh, cannot tell an unreadable comparison from no commits, so it keeps
	// the published commits, queues the commits source, which retries with its own backoff, and goes on with the rest.
	if (p.scope == "" || p.state.CommitRefresh) && compare != nil && compareUnavailable(err) {
		return p.keepCommits()
	}
	return err
}

// compareUnavailable reports a comparison that GitHub refused or answered without a commits array. A rate limit
// and a failed budget write are not refusals of this repository and fail as usual.
func compareUnavailable(err error) bool {
	if _, ok := errors.AsType[*github.BudgetError](err); ok {
		return false
	}
	var apiErr *github.APIError
	if !errors.As(err, &apiErr) || apiErr.Operation != "repos/compare-commits-with-basehead" || apiErr.Kind == github.KindRateLimited {
		return false
	}
	switch apiErr.Status {
	case http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity:
		return true
	}
	return errors.Is(err, github.ErrNullPage)
}

// keepCommits ends a commit listing without replacing the published commits. It moves on as finishCommits does, so
// a refresh after the pull requests never lists them again and a pull request source still publishes its own events.
func (p *contributionPass) keepCommits() error {
	refresh := p.state.CommitRefresh
	p.state = nestedState{}
	switch {
	case p.scope != "":
		p.cursor = models.ContributionCursor{Phase: models.PhaseDone}
	case refresh:
		p.cursor = models.ContributionCursor{Phase: models.PhaseIssues}
	default:
		p.cursor = models.ContributionCursor{Phase: models.PhasePulls}
	}
	return p.emitKept("commits")
}

// commitsPathMatches reports whether a checkpointed commit page belongs to the listing the window asks for.
func (p *contributionPass) commitsPathMatches(path string) bool {
	if p.window.ForkCompare != nil {
		return strings.HasPrefix(path, p.compareRoot())
	}
	u, err := url.Parse(path)
	if err != nil || strings.Contains(u.EscapedPath(), "/compare/") {
		return false
	}
	branch := ""
	if own := p.window.ForkOwnCommits; own != nil {
		branch = own.Branch
	}
	return u.Query().Get("sha") == branch
}

// restartCommits drops a listing checkpointed for another listing, so staged commits of both never mix.
func (p *contributionPass) restartCommits() error {
	p.state = nestedState{CommitRefresh: p.state.CommitRefresh}
	p.cursor.Next, p.cursor.ItemID, p.cursor.NestedStep, p.cursor.NestedURL = "", "", "", ""
	state, err := json.Marshal(p.state)
	if err != nil {
		return err
	}
	p.cursor.NestedState = state
	return p.emit(models.ContributionPage{Next: p.cursor, ResetCommits: true})
}

// emptyRepository reports GitHub's answer for a repository without commits. A 409 can also mean that the
// repository is unavailable, so only the empty message counts; any other 409 fails like other refusals.
func emptyRepository(err error) bool {
	var apiErr *github.APIError
	return hasStatus(err, http.StatusConflict, "repos/list-commits") && errors.As(err, &apiErr) &&
		strings.Contains(strings.ToLower(apiErr.Message), "repository is empty")
}

const comparePageSize = 100

func (p *contributionPass) compareRoot() string {
	c := p.window.ForkCompare
	return p.base + "/compare/" + url.PathEscape(c.Base) + "..." + url.PathEscape(c.Head) + "?"
}

func (p *contributionPass) comparePath(page int) string {
	return p.compareRoot() + "per_page=" + strconv.Itoa(comparePageSize) + "&page=" + strconv.Itoa(page)
}

// comparePages pages a compare response by page number; a short page is the last one. A page without a
// commits array fails as a null page, since only an explicit empty array shows that there are no commits.
func (p *contributionPass) comparePages(ctx context.Context, api API, path, operation string, saved []models.ContributionCommit, savedNext string, visit func([]models.ContributionCommit, string) (bool, error)) error {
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
			return invalidf("github %s: invalid page", operation)
		}
		page, err := strconv.Atoi(u.Query().Get("page"))
		if err != nil || page < 1 {
			return invalidf("github %s: invalid page", operation)
		}
		var body struct {
			Commits *[]models.ContributionCommit `json:"commits"`
		}
		if _, err := api.GetPage(ctx, path, operation, &body); err != nil {
			return err
		}
		if body.Commits == nil || *body.Commits == nil {
			return &github.APIError{Operation: operation, Status: http.StatusOK, Kind: github.KindInvalid, Message: "null page", Err: github.ErrNullPage, Malformed: true}
		}
		commits := *body.Commits
		next := ""
		if len(commits) >= comparePageSize {
			next = p.comparePath(page + 1)
		}
		stop, err := visit(commits, next)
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
		return invalidf("github commits: missing SHA")
	}
	// GitHub can return an empty author object when no account can be attributed.
	if commit.Author == nil || commit.Author.ID <= 0 || commit.Author.Login == "" {
		p.resetItem()
		return p.checkpoint(nil, nil, nil, nil)
	}
	if commit.Commit.Committer == nil || commit.Commit.Committer.Date.IsZero() {
		return invalidf("github commits: missing committer date")
	}
	if commit.Commit.Committer.Date.Before(since) || !commit.Commit.Committer.Date.Before(p.window.Until) {
		p.resetItem()
		return p.checkpoint(nil, nil, nil, nil)
	}
	if p.cursor.NestedStep == "" || p.cursor.NestedStep == "detail" {
		done, err := p.collectCommitDetail(ctx, commit, since)
		if err != nil || done {
			return err
		}
	} else if p.cursor.NestedStep == "commit_associations" && validCommitDetail(commit.SHA, p.state.Detail) {
		// Keep checkpointed stats available if this pass refreshes the commit again.
		p.cache[commit.SHA] = *p.state.Detail
	}
	if p.cursor.NestedStep != "commit_associations" || p.state.Detail == nil || p.cursor.NestedURL == "" {
		return checkpointf("github commits: incomplete association checkpoint")
	}
	return p.collectCommitAssociations(ctx, commit, since)
}

// finishCommit emits the commit event once its statistics and merge state are final. A fork whose parent cannot
// be read emits only commits of its own merged pull requests. Immutable statistics that were not stored before
// share the checkpoint with the event.
func (p *contributionPass) finishCommit(commit models.ContributionCommit, detail models.ContributionCommitDetail, merged, own bool, details []models.ContributionCommitDetail, since time.Time) error {
	metadata := models.ContributionMetadata{IsInMergedPR: merged, Additions: &detail.Additions, Deletions: &detail.Deletions}
	var events []models.Contribution
	if p.window.ForkOwnCommits == nil || own {
		if err := p.add(&events, since, "commit", commit.SHA, "commits", commit.Author, commit.Commit.Committer.Date, metadata); err != nil {
			return err
		}
	}
	p.resetItem()
	if err := p.checkpoint(events, details, nil, nil); err != nil {
		return err
	}
	p.recordCommitProcessed()
	return nil
}
