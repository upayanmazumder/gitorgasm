package webhook

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
)

// webhookObject retains identifiers and timestamps, never event bodies or messages.
type webhookObject struct {
	ID        int64     `json:"id"`
	Number    int64     `json:"number"`
	UpdatedAt time.Time `json:"updated_at"`
}

// dirtyContribution uses the documented push/pull_request/review/comment/issue
// webhook identities; collection is deferred to installation-authenticated reads.
func (w *Worker) dirtyContribution(ctx context.Context, tx pgx.Tx, client *river.Client[pgx.Tx], event string, p *webhookPayload, receivedAt time.Time) error {
	if p.Installation == nil || p.Installation.ID <= 0 || p.Repository == nil || p.Repository.ID <= 0 {
		return nil
	}
	repo, err := contributions.DirtyRepository(ctx, tx, p.Installation.ID, p.Repository.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var scope string
	var object *webhookObject
	deleted, fullHistory := false, false
	switch event {
	case "push":
		if repo.DefaultBranch == nil || p.Ref != "refs/heads/"+*repo.DefaultBranch {
			return nil
		}
		scope, fullHistory = "commits", p.Forced
	case "pull_request", "pull_request_review":
		object = p.PullRequest
		if object == nil || object.Number <= 0 {
			return nil
		}
		scope = "pull:" + strconv.FormatInt(object.Number, 10)
	case "issues":
		object = p.Issue
		if object == nil || object.Number <= 0 {
			return nil
		}
		scope = "issue:" + strconv.FormatInt(object.Number, 10)
	case "issue_comment", "pull_request_review_comment":
		object = p.Comment
		if object == nil || object.ID <= 0 {
			return nil
		}
		prefix := "comment:"
		if event == "pull_request_review_comment" {
			prefix = "review_comment:"
		}
		scope = prefix + strconv.FormatInt(object.ID, 10)
		deleted = p.Action == "deleted"
	default:
		return nil
	}
	eventTime := receivedAt
	if object != nil && !object.UpdatedAt.IsZero() {
		eventTime = object.UpdatedAt
	}
	if err := contributions.MarkDirtySource(ctx, tx, p.Installation.ID, repo.GitHubID, scope, eventTime, deleted, fullHistory); errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	_, err = client.InsertTx(ctx, tx, queue.IngestIncremental{InstallationID: p.Installation.ID}, nil)
	return err
}
