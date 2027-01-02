package contributions

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// listComments uses issues/list-comments-for-repo and
// pulls/list-review-comments-for-repo, including PR conversations. Full passes
// allow reconciliation to remove comments whose deletion webhook was lost.
func (p *contributionPass) listComments(ctx context.Context, review bool) error {
	endpoint, operation, kind, nextPhase := "/issues/comments", "issues/list-comments-for-repo", "comment", models.PhaseReviewComments
	if review {
		endpoint, operation, kind, nextPhase = "/pulls/comments", "pulls/list-review-comments-for-repo", "review_comment", models.PhaseDone
	}
	path := p.cursor.Next
	if path == "" {
		q := url.Values{"per_page": {"100"}}
		if p.options.WindowedComments {
			q.Set("since", sinceParam(p.window.ActivitySince))
		}
		path = p.base + endpoint + "?" + q.Encode()
	}
	return contributionPages(ctx, p.api, path, operation, func(comments []models.ContributionComment, next string) (bool, error) {
		var events []models.Contribution
		for _, comment := range comments {
			if err := p.commentEvent(&events, comment, kind); err != nil {
				return false, err
			}
		}
		var kinds []string
		if next == "" {
			p.cursor = models.ContributionCursor{Phase: nextPhase}
			kinds = []string{kind}
		} else {
			p.cursor = models.ContributionCursor{Phase: p.cursor.Phase, Next: next}
		}
		p.state = nestedState{}
		return false, p.checkpoint(events, nil, nil, kinds)
	})
}

// getComment uses issues/get-comment or pulls/get-review-comment. Missing source
// errors remain classified; only a worker's repository-access check permits deletion.
func (p *contributionPass) getComment(ctx context.Context, id int64, review bool) error {
	endpoint, operation, kind := "/issues/comments/", "issues/get-comment", "comment"
	if review {
		endpoint, operation, kind = "/pulls/comments/", "pulls/get-review-comment", "review_comment"
	}
	var comment models.ContributionComment
	if _, err := p.api.GetPage(ctx, p.base+endpoint+number(id), operation, &comment); err != nil {
		return err
	}
	if comment.ID != id {
		return invalidf("github comments: mismatched identity")
	}
	// A transferred issue takes its comments along, and GitHub redirects the old comment address.
	parent, segment := comment.IssueURL, "issues"
	if review {
		parent, segment = comment.PullRequestURL, "pulls"
	}
	if err := p.commentParent(ctx, kind+":"+number(id), parent, segment); err != nil {
		return err
	}
	var events []models.Contribution
	if err := p.commentEvent(&events, comment, kind); err != nil {
		return err
	}
	p.cursor = models.ContributionCursor{Phase: models.PhaseDone}
	p.state = nestedState{}
	return p.checkpoint(events, nil, []string{kind + ":" + number(id)}, nil)
}

func (p *contributionPass) commentEvent(events *[]models.Contribution, comment models.ContributionComment, kind string) error {
	if comment.ID <= 0 || comment.CreatedAt.IsZero() {
		return invalidf("github comments: missing identity or timestamp")
	}
	return p.add(events, p.floor, kind, number(comment.ID), kind+":"+number(comment.ID), comment.User, comment.CreatedAt, models.ContributionMetadata{})
}

// commentParent accepts a parent URL in this repository; parentRepository settles any other path.
func (p *contributionPass) commentParent(ctx context.Context, scope, raw, segment string) error {
	repoPath, ok := parentRepositoryPath(raw, segment)
	if !ok {
		return &ParentRepositoryError{Scope: scope}
	}
	return p.parentRepository(ctx, scope, repoPath)
}

// parentRepository accepts this repository's path. Another path counts as moved only when repos/get shows it under
// a different ID, since a renamed repository keeps its ID under a new name, or when it is hidden and ownHidden confirms it.
// https://docs.github.com/en/rest/repos/repos#get-a-repository
func (p *contributionPass) parentRepository(ctx context.Context, scope, repoPath string) error {
	unknown := &ParentRepositoryError{Scope: scope}
	if strings.EqualFold(repoPath, p.base) {
		return nil
	}
	var repo struct {
		ID int64 `json:"id"`
	}
	if _, err := p.api.GetPage(ctx, repoPath, "repos/get", &repo); err != nil {
		if github.IsKind(err, github.KindNotFound) && !passThrough(err) {
			return p.ownHidden(ctx, scope, repoPath)
		}
		return refusal(err, unknown)
	}
	switch {
	case repo.ID == p.repoID:
		return nil
	case repo.ID > 0:
		return &ParentRepositoryError{Scope: scope, Moved: true}
	default:
		return unknown
	}
}

// ownHidden settles a parent path that repos/get hides: a former name of this repository would redirect to it, so the
// parent is in another repository when this one answers under its own ID with a different current name.
func (p *contributionPass) ownHidden(ctx context.Context, scope, repoPath string) error {
	unknown := &ParentRepositoryError{Scope: scope}
	var own struct {
		ID       int64  `json:"id"`
		FullName string `json:"full_name"`
	}
	if _, err := p.api.GetPage(ctx, p.base, "repos/get", &own); err != nil {
		return refusal(err, unknown)
	}
	if own.ID != p.repoID || own.FullName == "" || strings.EqualFold("/repos/"+own.FullName, repoPath) {
		return unknown
	}
	return &ParentRepositoryError{Scope: scope, Moved: true, Hidden: true}
}

// passThrough reports a credential or budget failure, which keeps its own job retry.
func passThrough(err error) bool {
	if _, ok := errors.AsType[*github.CredentialError](err); ok {
		return true
	}
	_, ok := errors.AsType[*github.BudgetError](err)
	return ok
}

// refusal maps a refused repos/get to unknown ownership; a credential, budget, transient or rate-limit failure keeps its own retry.
func refusal(err error, unknown error) error {
	if passThrough(err) {
		return err
	}
	if github.IsKind(err, github.KindNotFound) || github.IsKind(err, github.KindForbidden) ||
		github.IsKind(err, github.KindUnauthorized) || github.IsKind(err, github.KindInvalid) {
		return unknown
	}
	return err
}

// parentRepositoryPath returns /repos/{owner}/{name} of an issue_url or pull_request_url.
func parentRepositoryPath(raw, segment string) (string, bool) {
	parts, ok := repositoryURLParts(raw)
	if !ok || len(parts) != 4 || parts[2] != segment {
		return "", false
	}
	if n, err := strconv.ParseInt(parts[3], 10, 64); err != nil || n <= 0 {
		return "", false
	}
	return "/repos/" + parts[0] + "/" + parts[1], true
}

// repositoryPath returns /repos/{owner}/{name} of an issue's repository_url.
func repositoryPath(raw string) (string, bool) {
	parts, ok := repositoryURLParts(raw)
	if !ok || len(parts) != 2 {
		return "", false
	}
	return "/repos/" + parts[0] + "/" + parts[1], true
}

// repositoryURLParts splits the path after /repos/ and requires an owner and a name.
// An Enterprise API base adds a path prefix before /repos/; nothing else may precede it.
func repositoryURLParts(raw string) ([]string, bool) {
	u, err := url.Parse(raw)
	if raw == "" || err != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, false
	}
	_, rest, ok := strings.Cut(u.EscapedPath(), "/repos/")
	if !ok {
		return nil, false
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return nil, false
	}
	return parts, true
}
