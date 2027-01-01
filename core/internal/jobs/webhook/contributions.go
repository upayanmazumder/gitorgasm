package webhook

import (
	"bytes"
	"context"
	"encoding/json"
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
	// PullRequest is present on an issues-event object that is a pull request.
	PullRequest json.RawMessage `json:"pull_request"`
}

// isPullRequest reports a JSON object marker; a missing, null or non-object value is not one.
func (o *webhookObject) isPullRequest() bool {
	return bytes.HasPrefix(bytes.TrimSpace(o.PullRequest), []byte("{"))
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
		// GitHub sends issues events for pull requests too (for example a milestone change).
		scope = "issue:" + strconv.FormatInt(object.Number, 10)
		if object.isPullRequest() {
			scope = "pull:" + strconv.FormatInt(object.Number, 10)
		}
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
