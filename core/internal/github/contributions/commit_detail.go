package contributions

import (
	"context"
	"net/url"
	"time"

	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
)

func (p *contributionPass) collectCommitDetail(ctx context.Context, commit models.ContributionCommit, since time.Time) (bool, error) {
	p.state.Commit = &commit
	detail, known := p.cache[commit.SHA]
	if known {
		commitDetailMemoryHit.Inc()
	} else if p.options.CommitDetail != nil {
		var err error
		detail, known, err = p.options.CommitDetail(ctx, commit.SHA)
		if err != nil {
			return false, err
		}
		if known {
			commitDetailDurableHit.Inc()
		}
	}
	fact, answered := p.facts[commit.SHA]
	var details []models.ContributionCommitDetail
	if !known {
		commitDetailCacheMiss.Inc()
		if answered {
			detail = fact.Detail
		} else {
			var response models.ContributionCommit
			if _, err := p.api.GetPage(ctx, p.base+"/commits/"+url.PathEscape(commit.SHA), "repos/get-commit", &response); err != nil {
				return false, err
			}
			if response.SHA != commit.SHA || response.Stats == nil || response.Stats.Additions == nil || response.Stats.Deletions == nil {
				return false, invalidf("github commits: missing immutable statistics")
			}
			detail = models.ContributionCommitDetail{SHA: commit.SHA, Additions: *response.Stats.Additions, Deletions: *response.Stats.Deletions}
		}
		details = []models.ContributionCommitDetail{detail}
	}
	if !validCommitDetail(commit.SHA, &detail) {
		return false, invalidf("github commits: invalid immutable statistics")
	}
	p.cache[commit.SHA] = detail
	// A fork that counts only its own pull requests needs one of them, not any merged one, to end the list early.
	decided := fact.Merged
	if p.window.ForkOwnCommits != nil {
		decided = fact.Own
	}
	if answered && (decided || fact.Complete) {
		// One checkpoint carries the event and any new statistics. A merged pull request
		// ends the REST list early because no later page can change the flag.
		if err := p.finishCommit(commit, detail, fact.Merged, fact.Own, details, since); err != nil {
			return false, err
		}
		commitAssociationGraphQL.Inc()
		return true, nil
	}
	p.state.Detail = &detail
	p.cursor.NestedStep = "commit_associations"
	p.cursor.NestedURL = p.base + "/commits/" + url.PathEscape(commit.SHA) + "/pulls?per_page=100"
	if err := p.checkpoint(nil, details, nil, nil); err != nil {
		return false, err
	}
	return false, nil
}

func validCommitDetail(sha string, detail *models.ContributionCommitDetail) bool {
	return detail != nil && detail.SHA == sha && detail.Additions >= 0 && detail.Deletions >= 0
}
