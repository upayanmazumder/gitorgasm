package contributions

import (
	"context"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

// loadStoredDetails reads the stored statistics of a page's in-window commits that are not in memory with
// one call, before any of them is collected. It covers every commit that loadCommitFacts queries batch by batch.
func (p *contributionPass) loadStoredDetails(ctx context.Context, commits []models.ContributionCommit, since time.Time) error {
	p.stored = nil
	if p.options.CommitDetails == nil {
		return nil
	}
	p.stored = make(map[string]*models.ContributionCommitDetail, len(commits))
	var shas []string
	for _, commit := range commits {
		// A checkpointed association list keeps its statistics in the nested state.
		resuming := commit.SHA == p.cursor.ItemID && p.cursor.NestedStep == "commit_associations"
		_, known := p.cache[commit.SHA]
		_, listed := p.stored[commit.SHA]
		if p.commitInWindow(commit, since) && !resuming && !known && !listed {
			p.stored[commit.SHA] = nil
			shas = append(shas, commit.SHA)
		}
	}
	if len(shas) == 0 {
		return nil
	}
	details, err := p.options.CommitDetails(ctx, shas)
	if err != nil {
		return err
	}
	for _, sha := range shas {
		if detail, ok := details[sha]; ok {
			p.stored[sha] = &detail
		}
	}
	return nil
}

// storedDetail returns the stored statistics of sha. A SHA that the page's read did not cover is read alone.
func (p *contributionPass) storedDetail(ctx context.Context, sha string) (models.ContributionCommitDetail, bool, error) {
	if p.options.CommitDetails == nil {
		return models.ContributionCommitDetail{}, false, nil
	}
	if detail, listed := p.stored[sha]; listed {
		if detail == nil {
			return models.ContributionCommitDetail{}, false, nil
		}
		return *detail, true, nil
	}
	details, err := p.options.CommitDetails(ctx, []string{sha})
	if err != nil {
		return models.ContributionCommitDetail{}, false, err
	}
	detail, ok := details[sha]
	return detail, ok, nil
}
