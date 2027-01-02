package contributions

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

const commitFactsOperation = "graphql/commit-facts"

// commitFactsBatch bounds one query. 100-commit queries took up to 6.6 s against a 10 s timeout.
const commitFactsBatch = 50

// commitFactsAssociations is how many associated pull requests one query reads for a commit.
// The REST list pages through all of them. A longer list uses REST for that commit, unless a merged one shows first.
const commitFactsAssociations = 10

// commitFacts is what GraphQL answered for one commit. It lives in memory for one commit page
// and never enters nestedState.
type commitFacts struct {
	Detail   models.ContributionCommitDetail
	Merged   bool // some associated PR has mergedAt before window.Until
	Own      bool // some associated PR is a merged pull request of the fork itself, see ForkOwnCommits
	Complete bool // association list fully read: nodes were returned and no further page follows
}

// graphQLCommit is the Commit fragment of commitFactsQuery. A pointer field is nil when GitHub did not answer it.
type graphQLCommit struct {
	Oid                    string `json:"oid"`
	Additions              *int64 `json:"additions"`
	Deletions              *int64 `json:"deletions"`
	AssociatedPullRequests *struct {
		PageInfo struct {
			HasNextPage bool `json:"hasNextPage"`
		} `json:"pageInfo"`
		// Nullable in the schema. Nil means the list was not read, which differs from an empty list.
		Nodes []*struct {
			Number         int64      `json:"number"`
			MergedAt       *time.Time `json:"mergedAt"`
			BaseRepository *struct {
				DatabaseID int64 `json:"databaseId"`
			} `json:"baseRepository"`
			BaseRefName         string `json:"baseRefName"`
			IsCrossRepository   bool   `json:"isCrossRepository"`
			HeadRepositoryOwner *struct {
				Login string `json:"login"`
			} `json:"headRepositoryOwner"`
		} `json:"nodes"`
	} `json:"associatedPullRequests"`
}

// commitInWindow reports whether collectCommit reads statistics and associations for the commit.
func (p *contributionPass) commitInWindow(commit models.ContributionCommit, since time.Time) bool {
	return commit.SHA != "" &&
		commit.Author != nil && commit.Author.ID > 0 && commit.Author.Login != "" &&
		commit.Commit.Committer != nil && !commit.Commit.Committer.Date.IsZero() &&
		!commit.Commit.Committer.Date.Before(since) && commit.Commit.Committer.Date.Before(p.window.Until)
}

// loadCommitFacts reads statistics and pull request associations for a page of commits in GraphQL batches.
// A commit without valid statistics or without an association connection gets no entry and uses REST for
// everything. A commit whose association list is unread or continues on a later page keeps its statistics
// and reads only its associations with REST. A failed query returns before any event or checkpoint, so a
// retry resumes from the same cursor.
func (p *contributionPass) loadCommitFacts(ctx context.Context, commits []models.ContributionCommit, since time.Time) error {
	p.facts = make(map[string]commitFacts, len(commits))
	var shas []string
	for _, commit := range commits {
		// A checkpointed association list resumes on its REST page.
		resuming := commit.SHA == p.cursor.ItemID && p.cursor.NestedStep == "commit_associations"
		if p.commitInWindow(commit, since) && !resuming {
			shas = append(shas, commit.SHA)
		}
	}
	for len(shas) > 0 {
		n := min(len(shas), commitFactsBatch)
		if err := p.queryCommitFacts(ctx, shas[:n]); err != nil {
			return err
		}
		shas = shas[n:]
	}
	return nil
}

func (p *contributionPass) queryCommitFacts(ctx context.Context, shas []string) error {
	// SHAs travel as variables, never in the query text.
	variables := make(map[string]any, len(shas)+2)
	variables["owner"], variables["name"] = p.owner, p.repo
	for i, sha := range shas {
		variables["c"+strconv.Itoa(i)] = sha
	}
	var data struct {
		Repository map[string]*graphQLCommit `json:"repository"`
	}
	own := p.window.ForkOwnCommits != nil
	ignore := missingCommitAlias
	if own {
		ignore = func(errType string, path []any) bool {
			return missingCommitAlias(errType, path) || hiddenPullSide(errType, path)
		}
	}
	// A missing object fails only its own alias; that commit falls back to REST below.
	if err := p.api.QueryPartial(ctx, commitFactsOperation, commitFactsQuery(len(shas), own), variables, &data, ignore); err != nil {
		return err
	}
	if data.Repository == nil {
		return &github.APIError{Operation: commitFactsOperation, Status: http.StatusOK, Kind: github.KindNotFound, Message: "repository not found"}
	}
	for i, sha := range shas {
		node := data.Repository["c"+strconv.Itoa(i)]
		if node == nil || node.Oid != sha || node.Additions == nil || node.Deletions == nil ||
			*node.Additions < 0 || *node.Deletions < 0 || node.AssociatedPullRequests == nil {
			continue // Incomplete answers use REST for this commit only.
		}
		merged, own := false, false
		// A null nodes list was never read, even when no further page follows.
		complete := node.AssociatedPullRequests.Nodes != nil && !node.AssociatedPullRequests.PageInfo.HasNextPage
		for _, pull := range node.AssociatedPullRequests.Nodes {
			if pull == nil || pull.Number <= 0 {
				// The connection allows a null entry; the REST list reads this commit's associations instead.
				complete = false
				continue
			}
			merged = merged || (pull.MergedAt != nil && pull.MergedAt.Before(p.window.Until))
			baseID, headOwner := int64(0), ""
			if pull.BaseRepository != nil {
				baseID = pull.BaseRepository.DatabaseID
			}
			if pull.HeadRepositoryOwner != nil {
				headOwner = pull.HeadRepositoryOwner.Login
			}
			own = own || p.ownPull(pull.MergedAt, baseID, pull.BaseRefName, !pull.IsCrossRepository, headOwner)
		}
		p.facts[sha] = commitFacts{
			Detail:   models.ContributionCommitDetail{SHA: sha, Additions: *node.Additions, Deletions: *node.Deletions},
			Merged:   merged,
			Own:      own,
			Complete: complete,
		}
	}
	return nil
}

// ownPull reports whether a pull request brought its commits into a fork whose parent cannot be read: it merged
// before the window's end into the fork's default branch, from the fork itself or from a known owner other than the
// parent's. A pull request of the parent's owner may carry the parent's own commits, so it never counts.
func (p *contributionPass) ownPull(mergedAt *time.Time, baseRepositoryID int64, baseRef string, sameRepository bool, headOwner string) bool {
	own := p.window.ForkOwnCommits
	if own == nil || mergedAt == nil || !mergedAt.Before(p.window.Until) || baseRepositoryID != p.repoID || baseRef != own.Branch {
		return false
	}
	return sameRepository || (headOwner != "" && !strings.EqualFold(headOwner, own.ParentOwner))
}

// missingCommitAlias matches a NOT_FOUND error on exactly one aliased commit, path ["repository", "cN"].
func missingCommitAlias(errType string, path []any) bool {
	if errType != "NOT_FOUND" || len(path) != 2 || path[0] != "repository" {
		return false
	}
	alias, ok := path[1].(string)
	return ok && len(alias) > 1 && alias[0] == 'c'
}

// hiddenPullSide matches a refused or missing base repository or head owner of one associated pull request, path
// ["repository", "cN", "associatedPullRequests", "nodes", i, field]. The field reads as null, which never counts.
func hiddenPullSide(errType string, path []any) bool {
	if (errType != "FORBIDDEN" && errType != "NOT_FOUND") || len(path) != 6 || path[0] != "repository" ||
		path[2] != "associatedPullRequests" || path[3] != "nodes" {
		return false
	}
	alias, ok := path[1].(string)
	if _, index := path[4].(float64); !ok || len(alias) < 2 || alias[0] != 'c' || !index {
		return false
	}
	return path[5] == "baseRepository" || path[5] == "headRepositoryOwner"
}

// commitFactsQuery selects the same immutable statistics and merged associations as repos/get-commit and
// repos/list-pull-requests-associated-with-commit. For a fork that counts only its own pull requests it also selects
// where each pull request came from and went to. Fields are verified against the public GraphQL schema on docs.github.com.
func commitFactsQuery(count int, own bool) string {
	pull := "number mergedAt"
	if own {
		pull += " baseRepository { databaseId } baseRefName isCrossRepository headRepositoryOwner { login }"
	}
	var b strings.Builder
	b.WriteString("query CommitFacts($owner: String!, $name: String!")
	for i := range count {
		fmt.Fprintf(&b, ", $c%d: GitObjectID!", i)
	}
	b.WriteString(") { repository(owner: $owner, name: $name) {")
	for i := range count {
		fmt.Fprintf(&b, " c%[1]d: object(oid: $c%[1]d) { ... on Commit { oid additions deletions"+
			" associatedPullRequests(first: %[2]d) { pageInfo { hasNextPage } nodes { %[3]s } } } }", i, commitFactsAssociations, pull)
	}
	b.WriteString(" } }")
	return b.String()
}
