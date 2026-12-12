package contributions

import (
	"context"
	"fmt"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func (p *contributionPass) collectCommitAssociations(ctx context.Context, commit models.ContributionCommit, since time.Time) error {
	return contributionPages(ctx, p.api, p.cursor.NestedURL, "repos/list-pull-requests-associated-with-commit", func(pulls []models.ContributionPull, next string) (bool, error) {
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
