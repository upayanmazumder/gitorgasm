package contributions

import (
	"context"
	"fmt"
	"net/url"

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
		return fmt.Errorf("github comments: mismatched identity")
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
		return fmt.Errorf("github comments: missing identity or timestamp")
	}
	return p.add(events, p.floor, kind, number(comment.ID), kind+":"+number(comment.ID), comment.User, comment.CreatedAt, models.ContributionMetadata{})
}
