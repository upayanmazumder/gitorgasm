package contributions

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// listIssues uses issues/list-for-repo and excludes its pull-request objects.
func (p *contributionPass) listIssues(ctx context.Context) error {
	if p.state.IssueInventory {
		return p.issueInventory(ctx)
	}
	q := url.Values{"state": {"all"}, "sort": {"updated"}, "direction": {"desc"}, "per_page": {"100"}, "since": {sinceParam(p.window.ActivitySince)}}
	path := p.cursor.Next
	if path == "" {
		path = p.base + "/issues?" + q.Encode()
	}
	pagePath := path
	var saved []models.ContributionIssue
	var savedNext string
	if p.state.Parent != nil {
		saved, savedNext = p.state.Parent.Issues, p.state.Parent.Next
	}
	return contributionParentPages(ctx, p.api, path, "issues/list-for-repo", saved, savedNext, func(issues []models.ContributionIssue, next string) (bool, error) {
		p.cursor.Next = pagePath
		p.state.Parent = &parentPage{Issues: issues, Next: next}
		start, err := resumeIndex(issues, p.cursor, func(v models.ContributionIssue) string { return number(v.Number) })
		if err != nil {
			return false, err
		}
		for _, issue := range issues[start:] {
			if issue.ID <= 0 || issue.Number <= 0 || issue.UpdatedAt.IsZero() {
				return false, invalidf("github issues: missing identity or timestamp")
			}
			if issue.PullRequest != nil || issue.UpdatedAt.Before(p.window.ActivitySince) {
				continue
			}
			if p.cursor.ItemID != number(issue.Number) || p.cursor.NestedStep == "" {
				p.resetItem()
				p.cursor.ItemID = number(issue.Number)
			}
			if err := p.collectIssue(ctx, issue.Number); err != nil {
				_, wrongKind := errors.AsType[*WrongKindError](err)
				kept := keptIssue(err)
				// A listed issue that became a pull request, moved away or cannot be located is not this
				// phase's to collect; keep the pass going.
				if !wrongKind && kept == "" {
					return false, err
				}
				p.resetItem()
				if kept != "" {
					// A move is verified, and the old facts retired, only by the issue's own source, which also
					// queues the destination; until then the published facts stay.
					if err := p.emitKept(kept); err != nil {
						return false, err
					}
				}
			}
		}
		if next != "" {
			p.cursor.Next, p.cursor.ItemID = next, ""
			p.state.Parent = nil
			p.resetItem()
			pagePath = next
			return false, p.checkpoint(nil, nil, nil, nil)
		}
		if p.options.StoredIssues != nil && p.scope == "" {
			return true, p.startIssueInventory(ctx)
		}
		return true, p.advance(models.PhaseComments)
	})
}

// keptIssue is the scope of an issue that redirected elsewhere or to a target that did not show where it is, or empty.
func keptIssue(err error) string {
	if e, ok := errors.AsType[*MovedError](err); ok {
		return e.Scope
	}
	if e, ok := errors.AsType[*UnverifiedRedirectError](err); ok {
		return e.Scope
	}
	if e, ok := errors.AsType[*RedirectTargetUnavailableError](err); ok {
		return e.Scope
	}
	return ""
}

// WrongKindError reports an issue source that is a pull request of the same repository and number.
type WrongKindError struct {
	Scope      string
	Equivalent string
}

func (e *WrongKindError) Error() string {
	return "github contributions: source " + e.Scope + " is " + e.Equivalent
}

// ownRepositoryURL reports whether an issues/get repository_url names this pass's repository.
func (p *contributionPass) ownRepositoryURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	// An Enterprise API base adds a path prefix before /repos/; nothing else may precede it.
	path, base := strings.ToLower(u.EscapedPath()), strings.ToLower(p.base)
	prefix, ok := strings.CutSuffix(path, base)
	return ok && !strings.Contains(prefix+"/", "/repos/")
}

// collectIssue reads issues/get, including when a delayed webhook names old history.
func (p *contributionPass) collectIssue(ctx context.Context, id int64) error {
	if p.cursor.NestedStep == "" || p.cursor.NestedStep == "detail" {
		var issue models.ContributionIssue
		byID, err := p.getIssue(ctx, id, &issue)
		if err != nil {
			return err
		}
		own := byID || p.ownRepositoryURL(issue.RepositoryURL)
		if !own && p.scope != "" && issue.RepositoryURL != "" {
			// getIssue settled any redirect; a direct answer naming another repository path is settled by that path's ID.
			scope := "issue:" + number(id)
			repoPath, ok := repositoryPath(issue.RepositoryURL)
			if !ok {
				return &ParentRepositoryError{Scope: scope}
			}
			if err := p.parentRepository(ctx, scope, repoPath); err != nil {
				return err
			}
			own = true
		}
		if issue.PullRequest != nil && issue.ID > 0 && issue.Number == id && own {
			return &WrongKindError{Scope: "issue:" + number(id), Equivalent: "pull:" + number(id)}
		}
		if issue.ID <= 0 || issue.Number != id || issue.CreatedAt.IsZero() || issue.UpdatedAt.IsZero() || issue.PullRequest != nil {
			return invalidf("github issues: invalid detail")
		}
		p.state.Issue = &issue
		p.cursor.NestedStep = "timeline"
		p.cursor.NestedURL = p.base + "/issues/" + number(id) + "/timeline?per_page=100"
		if err := p.checkpoint(nil, nil, nil, nil); err != nil {
			return err
		}
	}
	if p.cursor.NestedStep != "timeline" || p.state.Issue == nil {
		return checkpointf("github issues: incomplete timeline checkpoint")
	}
	return p.timeline(ctx, id, false)
}

// timeline uses issues/list-events-for-timeline. Only typed cross-references
// establish link flags; connected events and mention text establish neither.
func (p *contributionPass) timeline(ctx context.Context, id int64, pull bool) error {
	if p.cursor.NestedURL == "" {
		return checkpointf("github timeline: missing page checkpoint")
	}
	return contributionPages(ctx, p.api, p.cursor.NestedURL, "issues/list-events-for-timeline", func(events []models.ContributionIssueEvent, next string) (bool, error) {
		for _, event := range events {
			if !event.CreatedAt.IsZero() && !event.CreatedAt.Before(p.window.Until) {
				continue
			}
			if event.Event == "cross-referenced" && event.Source != nil && event.Source.Type == "issue" && event.Source.Issue != nil {
				if event.Source.Issue.PullRequest != nil {
					p.state.HasLinkedPR = true
				} else {
					p.state.HasLinkedIssue = true
				}
			}
			if !pull && event.Event == "closed" && event.Actor != nil {
				if event.ID <= 0 || event.CreatedAt.IsZero() {
					return false, invalidf("github timeline: missing close identity")
				}
				if err := p.add(&p.state.Events, p.floor, "issue_close", number(event.ID), "issue:"+number(id), event.Actor, event.CreatedAt, models.ContributionMetadata{}); err != nil {
					return false, err
				}
			}
		}
		if next != "" {
			p.cursor.NestedURL = next
			return false, p.checkpoint(nil, nil, nil, nil)
		}
		if pull {
			return false, p.finishPull(id)
		}
		return false, p.finishIssue(id)
	})
}

func (p *contributionPass) finishIssue(id int64) error {
	issue := p.state.Issue
	metadata := models.ContributionMetadata{HasLinkedIssue: p.state.HasLinkedIssue, HasLinkedPR: p.state.HasLinkedPR, State: issue.State}
	scope := "issue:" + number(id)
	events := p.state.Events
	for i := range events {
		bot := events[i].Metadata.IsBot
		events[i].Metadata = metadata
		events[i].Metadata.IsBot = bot
	}
	if err := p.add(&events, p.floor, "issue_open", number(issue.ID), scope, issue.User, issue.CreatedAt, metadata); err != nil {
		return err
	}
	p.resetItem()
	return p.checkpoint(events, nil, []string{scope}, nil)
}
