package contributions

import (
	"context"
	"fmt"
	"net/http"
	"slices"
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

// commitFacts is what GraphQL answered for one commit. Answered is false for a queried commit that
// uses REST for everything. The page snapshot keeps it until the commit is consumed.
type commitFacts struct {
	Detail   models.ContributionCommitDetail `json:"detail,omitzero"`
	Merged   bool                            `json:"merged,omitempty"`   // some associated PR has mergedAt before window.Until
	Complete bool                            `json:"complete,omitempty"` // association list fully read: nodes were returned and no further page follows
	Answered bool                            `json:"answered,omitempty"`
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
			Number   int64      `json:"number"`
			MergedAt *time.Time `json:"mergedAt"`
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

// loadCommitFacts reads statistics and pull request associations in one GraphQL batch when the first
// commit still needs them. The batch holds the next commits of the page that need them, so a slice queries
// only what it is about to consume. A commit without valid statistics or without an association connection
// uses REST for everything. A commit whose association list is unread or continues on a later page keeps
// its statistics and reads only its associations with REST. A failed query returns before the event or
// checkpoint of the commit that needed it, so a retry resumes from the same cursor.
func (p *contributionPass) loadCommitFacts(ctx context.Context, commits []models.ContributionCommit, since time.Time) error {
	if len(commits) == 0 || !p.needsCommitFacts(commits[0], since) {
		return nil
	}
	var shas []string
	for _, commit := range commits {
		if p.needsCommitFacts(commit, since) && !slices.Contains(shas, commit.SHA) {
			shas = append(shas, commit.SHA)
			if len(shas) == commitFactsBatch {
				break
			}
		}
	}
	return p.queryCommitFacts(ctx, shas)
}

// needsCommitFacts reports an in-window commit without an answer; a checkpointed association list resumes on its REST page.
func (p *contributionPass) needsCommitFacts(commit models.ContributionCommit, since time.Time) bool {
	if _, queried := p.facts[commit.SHA]; queried || !p.commitInWindow(commit, since) {
		return false
	}
	return commit.SHA != p.cursor.ItemID || p.cursor.NestedStep != "commit_associations"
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
	// A missing object fails only its own alias; that commit falls back to REST below.
	if err := p.api.QueryPartial(ctx, commitFactsOperation, commitFactsQuery(len(shas)), variables, &data, missingCommitAlias); err != nil {
		return err
	}
	if data.Repository == nil {
		return &github.APIError{Operation: commitFactsOperation, Status: http.StatusOK, Kind: github.KindNotFound, Message: "repository not found"}
	}
	for i, sha := range shas {
		node := data.Repository["c"+strconv.Itoa(i)]
		if node == nil || node.Oid != sha || node.Additions == nil || node.Deletions == nil ||
			*node.Additions < 0 || *node.Deletions < 0 || node.AssociatedPullRequests == nil {
			p.facts[sha] = commitFacts{} // Incomplete answers use REST for this commit only.
			continue
		}
		merged := false
		// A null nodes list was never read, even when no further page follows.
		complete := node.AssociatedPullRequests.Nodes != nil && !node.AssociatedPullRequests.PageInfo.HasNextPage
		for _, pull := range node.AssociatedPullRequests.Nodes {
			if pull == nil || pull.Number <= 0 {
				// The connection allows a null entry; the REST list reads this commit's associations instead.
				complete = false
				continue
			}
			merged = merged || (pull.MergedAt != nil && pull.MergedAt.Before(p.window.Until))
		}
		p.facts[sha] = commitFacts{
			Detail:   models.ContributionCommitDetail{SHA: sha, Additions: *node.Additions, Deletions: *node.Deletions},
			Merged:   merged,
			Complete: complete,
			Answered: true,
		}
	}
	return nil
}

// missingCommitAlias matches a NOT_FOUND error on exactly one aliased commit, path ["repository", "cN"].
func missingCommitAlias(errType string, path []any) bool {
	if errType != "NOT_FOUND" || len(path) != 2 || path[0] != "repository" {
		return false
	}
	alias, ok := path[1].(string)
	return ok && len(alias) > 1 && alias[0] == 'c'
}

// commitFactsQuery selects the same immutable statistics and merged associations as repos/get-commit and
// repos/list-pull-requests-associated-with-commit. Fields are verified against the public GraphQL schema on docs.github.com.
func commitFactsQuery(count int) string {
	var b strings.Builder
	b.WriteString("query CommitFacts($owner: String!, $name: String!")
	for i := range count {
		fmt.Fprintf(&b, ", $c%d: GitObjectID!", i)
	}
	b.WriteString(") { repository(owner: $owner, name: $name) {")
	for i := range count {
		fmt.Fprintf(&b, " c%[1]d: object(oid: $c%[1]d) { ... on Commit { oid additions deletions"+
			" associatedPullRequests(first: %[2]d) { pageInfo { hasNextPage } nodes { number mergedAt } } } }", i, commitFactsAssociations)
	}
	b.WriteString(" } }")
	return b.String()
}
