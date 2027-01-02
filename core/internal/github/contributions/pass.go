package contributions

import (
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// nestedState contains normalized facts only, and survives every nested page.
type nestedState struct {
	Parent         *parentPage                      `json:"parent,omitempty"`
	Pull           *models.ContributionPull         `json:"pull,omitempty"`
	Issue          *models.ContributionIssue        `json:"issue,omitempty"`
	Commit         *models.ContributionCommit       `json:"commit,omitempty"`
	Detail         *models.ContributionCommitDetail `json:"detail,omitempty"`
	Events         []models.Contribution            `json:"events,omitempty"`
	HasLinkedIssue bool                             `json:"has_linked_issue,omitempty"`
	HasLinkedPR    bool                             `json:"has_linked_pr,omitempty"`
	Merged         bool                             `json:"merged,omitempty"`
	RefreshCommits bool                             `json:"refresh_commits,omitempty"`
	CommitRefresh  bool                             `json:"commit_refresh,omitempty"`
	// IssueInventory marks the issue phase's complete listing; UnseenIssues are the stored issues it has not listed yet.
	IssueInventory bool    `json:"issue_inventory,omitempty"`
	UnseenIssues   []int64 `json:"unseen_issues,omitempty"`
}

// Parent snapshots prevent page movement or deletion from stranding a nested cursor.
type parentPage struct {
	Pulls   []models.ContributionPull   `json:"pulls,omitempty"`
	Issues  []models.ContributionIssue  `json:"issues,omitempty"`
	Commits []models.ContributionCommit `json:"commits,omitempty"`
	Next    string                      `json:"next,omitempty"`
	// CommitFacts keeps GraphQL answers for commits of this page that are not consumed yet, so a later
	// slice does not query them again. A checkpoint without it queries them.
	CommitFacts map[string]commitFacts `json:"commit_facts,omitempty"`
}

type contributionPass struct {
	api         API
	repoID      int64
	owner, repo string // GraphQL addresses a repository by name, not by the escaped REST base path.
	base        string
	window      models.ContributionWindow
	from        models.ContributionCursor
	options     Options
	emit        func(models.ContributionPage) error
	state       nestedState
	cursor      models.ContributionCursor
	scope       string
	cache       map[string]models.ContributionCommitDetail
	facts       map[string]commitFacts // GraphQL answers for the current commit page; shared with state.Parent.
	floor       time.Time              // earliest kept activity: HistoryStart or a fork's creation
	// The page's stored statistics by SHA, read at once; nil marks a SHA without a record.
	stored map[string]*models.ContributionCommitDetail
}

func (p *contributionPass) add(batch *[]models.Contribution, since time.Time, kind, source, scope string, user *models.ContributionUser, at time.Time, metadata models.ContributionMetadata) error {
	if user == nil || at.IsZero() || at.Before(since) || !at.Before(p.window.Until) {
		return nil
	}
	if user.ID <= 0 || user.Login == "" || source == "" {
		return invalidf("github contributions: invalid %s identity", kind)
	}
	metadata.IsBot = models.IsBotAccount(user.Type, user.Login)
	*batch = append(*batch, models.Contribution{
		EventID: strconv.FormatInt(p.repoID, 10) + ":" + kind + ":" + source, RepositoryID: p.repoID,
		UserID: user.ID, Login: user.Login, Kind: kind, OccurredAt: at, IsBot: metadata.IsBot,
		Metadata: metadata, SourceScope: scope,
	})
	return nil
}

func (p *contributionPass) checkpoint(events []models.Contribution, details []models.ContributionCommitDetail, scopes, kinds []string) error {
	state, err := json.Marshal(p.state)
	if err != nil {
		return err
	}
	p.cursor.NestedState = state
	return p.emit(models.ContributionPage{Events: events, Next: p.cursor, CommitDetails: details, CompletedScopes: scopes, CompletedKinds: kinds})
}

// emitKept checkpoints a scope whose published facts a full-history replacement must keep.
func (p *contributionPass) emitKept(scope string) error {
	state, err := json.Marshal(p.state)
	if err != nil {
		return err
	}
	p.cursor.NestedState = state
	return p.emit(models.ContributionPage{Next: p.cursor, KeptScopes: []string{scope}})
}

func (p *contributionPass) resetItem() {
	p.state = nestedState{Parent: p.state.Parent, RefreshCommits: p.state.RefreshCommits, CommitRefresh: p.state.CommitRefresh}
	p.cursor.NestedStep = ""
	p.cursor.NestedURL = ""
}

func (p *contributionPass) advance(phase string) error {
	p.state = nestedState{}
	p.cursor = models.ContributionCursor{Phase: phase}
	return p.checkpoint(nil, nil, nil, nil)
}

// GitHub compares since strictly and with second precision.
func sinceParam(at time.Time) string {
	return at.UTC().Truncate(time.Second).Add(-time.Second).Format(time.RFC3339)
}

// hasStatus matches one answer of one operation; an answer whose budget could not be recorded stays a budget failure.
func hasStatus(err error, status int, operation string) bool {
	if _, ok := errors.AsType[*github.BudgetError](err); ok {
		return false
	}
	var apiErr *github.APIError
	return errors.As(err, &apiErr) && apiErr.Status == status && apiErr.Operation == operation
}

// resumeIndex skips completed items but never skips an unfinished nested item.
func resumeIndex[T any](items []T, cursor models.ContributionCursor, id func(T) string) (int, error) {
	if cursor.ItemID == "" {
		return 0, nil
	}
	for i, item := range items {
		if id(item) == cursor.ItemID {
			if cursor.NestedStep == "" {
				return i + 1, nil
			}
			return i, nil
		}
	}
	return 0, checkpointf("github contributions: checkpointed parent item is no longer on its page")
}

func number(v int64) string { return strconv.FormatInt(v, 10) }
