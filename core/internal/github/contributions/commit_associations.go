package contributions

import (
	"context"
	"strings"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// associatedPull is the part of a repos/list-pull-requests-associated-with-commit entry that decides a commit's merge state.
type associatedPull struct {
	ID       int64      `json:"id"`
	Number   int64      `json:"number"`
	MergedAt *time.Time `json:"merged_at"`
	Base     struct {
		Ref  string `json:"ref"`
		Repo *struct {
			ID int64 `json:"id"`
		} `json:"repo"`
	} `json:"base"`
	Head struct {
		Label string `json:"label"`
		Repo  *struct {
			ID int64 `json:"id"`
		} `json:"repo"`
	} `json:"head"`
}

func (p *contributionPass) collectCommitAssociations(ctx context.Context, commit models.ContributionCommit, since time.Time) error {
	return contributionPages(ctx, p.api, p.cursor.NestedURL, "repos/list-pull-requests-associated-with-commit", func(pulls []associatedPull, next string) (bool, error) {
		for _, pull := range pulls {
			if pull.ID <= 0 || pull.Number <= 0 {
				return false, invalidf("github commit associations: missing pull identity")
			}
			if pull.MergedAt != nil && pull.MergedAt.Before(p.window.Until) {
				p.state.Merged = true
			}
			baseID, headOwner := int64(0), ""
			if pull.Base.Repo != nil {
				baseID = pull.Base.Repo.ID
			}
			// Like GraphQL's headRepositoryOwner, the head's owner is known only while its repository exists.
			if pull.Head.Repo != nil {
				headOwner, _, _ = strings.Cut(pull.Head.Label, ":")
			}
			same := pull.Head.Repo != nil && pull.Head.Repo.ID == p.repoID
			if p.ownPull(pull.MergedAt, baseID, pull.Base.Ref, same, headOwner) {
				p.state.Own = true
			}
		}
		if next != "" {
			p.cursor.NestedURL = next
			return false, p.checkpoint(nil, nil, nil, nil)
		}
		if err := p.finishCommit(commit, *p.state.Detail, p.state.Merged, p.state.Own, nil, since); err != nil {
			return false, err
		}
		commitAssociationREST.Inc()
		return false, nil
	})
}
