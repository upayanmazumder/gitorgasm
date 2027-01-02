package contributions

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// maxIssueRedirects bounds how many same-repository redirects one issues/get read follows.
const maxIssueRedirects = 3

// MovedError reports an issue source that GitHub redirects to an issue of another repository; a repository hidden
// from this installation leaves RepositoryID and Number zero. Location is GitHub's target, relative to the API base URL.
// https://docs.github.com/en/rest/issues/issues#get-an-issue answers 301 for a transferred issue.
type MovedError struct {
	Scope        string
	RepositoryID int64
	Number       int64
	Location     string
}

func (e *MovedError) Error() string {
	if e.RepositoryID == 0 {
		return "github contributions: source " + e.Scope + " moved to a hidden repository"
	}
	return "github contributions: source " + e.Scope + " moved to repository " + number(e.RepositoryID)
}

// UnverifiedRedirectError reports a redirect whose target does not prove where the issue now is.
type UnverifiedRedirectError struct{ Scope string }

func (e *UnverifiedRedirectError) Error() string {
	return "github contributions: source " + e.Scope + " redirected to an unverified target"
}

// RedirectTargetUnavailableError reports a redirect to a named repository that repos/get refused, so
// where the issue is stays unknown. Status is GitHub's answer to repos/get.
type RedirectTargetUnavailableError struct {
	Scope  string
	Status int
}

func (e *RedirectTargetUnavailableError) Error() string {
	return "github contributions: source " + e.Scope + " redirected to a repository that answered " + strconv.Itoa(e.Status)
}

// RepositoryReassignedError reports that the stored repository name now resolves to another repository ID,
// as after a rename whose old name a new repository took, so a read by that name is not this source's.
// RepositoryID is zero when the answer named no repository, which proves no more.
type RepositoryReassignedError struct {
	Scope        string
	RepositoryID int64
}

func (e *RepositoryReassignedError) Error() string {
	if e.RepositoryID == 0 {
		return "github contributions: source " + e.Scope + " was answered without its repository"
	}
	return "github contributions: source " + e.Scope + " is read by a name that now belongs to repository " + number(e.RepositoryID)
}

// issueTarget is a redirect target named by repository ID and issue number; zero values mean unknown.
type issueTarget struct{ repositoryID, number int64 }

// repositoryName matches the characters GitHub allows in an owner or repository name.
var repositoryName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// getIssue reads issues/get without following redirects blindly. A redirect to the same repository ID
// and number, as a repository rename gives, is followed as given; byID then reports that the target proved the repository.
func (p *contributionPass) getIssue(ctx context.Context, id int64, issue *models.ContributionIssue) (byID bool, err error) {
	scope := "issue:" + number(id)
	path := p.base + "/issues/" + number(id)
	for hop := 0; ; hop++ {
		err := p.api.GetObject(ctx, path, "issues/get", issue)
		if passThrough(err) {
			// The client joins a budget or credential failure to GitHub's answer; the job retries before it reads the answer.
			return false, err
		}
		redirect, ok := errors.AsType[*github.RedirectError](err)
		if !ok {
			if err == nil && hop == 0 && p.scope != "" {
				// A direct answer by name proves nothing about the repository ID: GitHub stops redirecting an old
				// name once another repository takes it, so the name must still resolve to this repository.
				err = p.ownName(ctx, scope)
			}
			return hop > 0, err
		}
		if hop == maxIssueRedirects {
			return false, &UnverifiedRedirectError{Scope: scope}
		}
		target, err := p.issueTarget(ctx, scope, redirect.Path)
		switch {
		case err != nil:
			return false, err
		case target.repositoryID < 0:
			// Hidden from this installation, so neither its ID nor the new number is known.
			return false, &MovedError{Scope: scope, Location: redirect.Path}
		case target.repositoryID == 0 || target.number == 0:
			return false, &UnverifiedRedirectError{Scope: scope}
		case target.repositoryID != p.repoID:
			return false, &MovedError{Scope: scope, RepositoryID: target.repositoryID, Number: target.number, Location: redirect.Path}
		case target.number != id:
			return false, &UnverifiedRedirectError{Scope: scope}
		}
		// Follow GitHub's own Location, which now names the proven repository and the same number.
		path = redirect.Path
	}
}

// issueTarget parses /repositories/{id}/issues/{n} or /repos/{owner}/{repo}/issues/{n}; a named
// repository is resolved to its stable ID with repos/get. Anything else is an unknown target.
func (p *contributionPass) issueTarget(ctx context.Context, scope, path string) (issueTarget, error) {
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	var target issueTarget
	switch {
	case len(segments) == 4 && segments[0] == "repositories" && segments[2] == "issues":
		target.repositoryID = positiveNumber(segments[1])
	case len(segments) == 5 && segments[0] == "repos" && segments[3] == "issues" &&
		repositoryName.MatchString(segments[1]) && repositoryName.MatchString(segments[2]):
		// https://docs.github.com/en/rest/repos/repos#get-a-repository
		var repo struct {
			ID int64 `json:"id"`
		}
		repoPath := "/repos/" + segments[1] + "/" + segments[2]
		if _, err := p.api.GetPage(ctx, repoPath, "repos/get", &repo); err != nil {
			if passThrough(err) {
				return issueTarget{}, err
			}
			// A refusal is GitHub's answer about the target, not proof about the issue; anything else is the job's to retry.
			apiErr, ok := errors.AsType[*github.APIError](err)
			if !ok || apiErr.Status <= 0 || github.IsKind(err, github.KindRateLimited) || github.IsKind(err, github.KindTransient) {
				return issueTarget{}, err
			}
			if github.IsKind(err, github.KindNotFound) {
				// A hidden target is another repository when this one answers under its own ID and another name.
				herr := p.ownHidden(ctx, scope, repoPath)
				parent, ok := errors.AsType[*ParentRepositoryError](herr)
				if ok && parent.Moved {
					return issueTarget{repositoryID: -1}, nil
				}
				if !ok {
					return issueTarget{}, herr
				}
			}
			return issueTarget{}, &RedirectTargetUnavailableError{Scope: scope, Status: apiErr.Status}
		}
		target.repositoryID = max(repo.ID, 0)
	default:
		return issueTarget{}, nil
	}
	target.number = positiveNumber(segments[len(segments)-1])
	return target, nil
}

// MoveUnconfirmedError reports a transfer whose new place GitHub did not show: the issue at its Location was not
// readable, had another number, or was not shown in another repository. Status is GitHub's refusal, or 0.
type MoveUnconfirmedError struct {
	Scope  string
	Status int
}

func (e *MoveUnconfirmedError) Error() string {
	return "github contributions: source " + e.Scope + " moved to a place that answered " + strconv.Itoa(e.Status)
}

// ConfirmMove reads the moved issue once at GitHub's Location, without following a further redirect. The move is
// confirmed only by a 200 with the Location's number whose repository_url resolves, by repos/get, to a repository
// other than repoID, and to the Location's repository ID when it names one.
// https://docs.github.com/en/rest/issues/issues#get-an-issue
func ConfirmMove(ctx context.Context, api API, repoID int64, moved *MovedError) error {
	unconfirmed := &MoveUnconfirmedError{Scope: moved.Scope}
	segments := strings.Split(strings.TrimPrefix(moved.Location, "/"), "/")
	if len(segments) < 2 || segments[len(segments)-2] != "issues" {
		return unconfirmed
	}
	want := positiveNumber(segments[len(segments)-1])
	if want == 0 || (moved.Number > 0 && moved.Number != want) {
		return unconfirmed
	}
	var issue models.ContributionIssue
	if err := api.GetObject(ctx, moved.Location, "issues/get", &issue); err != nil {
		return moveRefusal(err, unconfirmed)
	}
	repoPath, ok := repositoryPath(issue.RepositoryURL)
	if issue.ID <= 0 || issue.Number != want || !ok {
		return unconfirmed
	}
	var repo struct {
		ID int64 `json:"id"`
	}
	if _, err := api.GetPage(ctx, repoPath, "repos/get", &repo); err != nil {
		return moveRefusal(err, unconfirmed)
	}
	if repo.ID <= 0 || repo.ID == repoID || (moved.RepositoryID > 0 && repo.ID != moved.RepositoryID) {
		return unconfirmed
	}
	return nil
}

// moveRefusal keeps GitHub's refusal of the destination as an unconfirmed move; a redirect proves no place either.
func moveRefusal(err error, unconfirmed *MoveUnconfirmedError) error {
	if passThrough(err) {
		return err
	}
	if _, ok := errors.AsType[*github.RedirectError](err); ok {
		return unconfirmed
	}
	apiErr, ok := errors.AsType[*github.APIError](err)
	if ok && apiErr.Status > 0 {
		unconfirmed.Status = apiErr.Status
	}
	return refusal(err, unconfirmed)
}

// ownName requires repos/get for the stored name, which follows a rename redirect, to answer this pass's repository ID.
// https://docs.github.com/en/rest/repos/repos#get-a-repository
func (p *contributionPass) ownName(ctx context.Context, scope string) error {
	var repo struct {
		ID int64 `json:"id"`
	}
	if _, err := p.api.GetPage(ctx, p.base, "repos/get", &repo); err != nil {
		return err
	}
	if repo.ID != p.repoID {
		return &RepositoryReassignedError{Scope: scope, RepositoryID: repo.ID}
	}
	return nil
}

// positiveNumber parses a canonical positive decimal, or returns 0.
func positiveNumber(text string) int64 {
	v, err := strconv.ParseInt(text, 10, 64)
	if err != nil || v <= 0 || number(v) != text {
		return 0
	}
	return v
}
