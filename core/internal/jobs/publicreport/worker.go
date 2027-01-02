// Package publicreport builds reports for organizations without the app from public GitHub data.
package publicreport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	"github.com/upayanmazumder/gitorgasm/core/internal/github/models"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/publicreports"
)

// Collection limits. They are fixed so a report costs a bounded number of GitHub requests.
const (
	reportWindow          = 30 * 24 * time.Hour
	publicReportRepoLimit = 20
	memberPages           = 10
	minSnooze             = time.Minute
	failureWriteTimeout   = 10 * time.Second
)

// Stable error codes stored on a failed report; the web client maps them to messages.
const (
	codeDisabled       = "public_reports_disabled"
	codeNotFound       = "organization_not_found"
	codeCollectFailure = "collection_failed"
)

// Worker collects one organization's public activity with the server's public token and scores it in memory.
type Worker struct {
	river.WorkerDefaults[queue.CollectPublicReport]
	Pool   *pgxpool.Pool
	GitHub *github.Client
	Token  string
	Scorer *scorer.Runner
	Now    func() time.Time
}

func (w *Worker) Timeout(*river.Job[queue.CollectPublicReport]) time.Duration {
	return queue.PublicReportTimeout
}

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.CollectPublicReport]) error {
	key := strings.ToLower(job.Args.Login)
	if w.Token == "" {
		return w.cancel(ctx, key, codeDisabled, errors.New("public reports are disabled: GITHUB_PUBLIC_TOKEN is not set"))
	}
	if err := publicreports.Start(ctx, w.Pool, key); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return river.JobCancel(err)
		}
		return err
	}
	now := w.Now().UTC()
	api := w.GitHub.WithToken(w.Token)

	org, err := api.Organization(ctx, key)
	if github.IsKind(err, github.KindNotFound) {
		return w.cancel(ctx, key, codeNotFound, err)
	}
	if github.IsKind(err, github.KindUnauthorized) || github.IsKind(err, github.KindForbidden) {
		return w.cancel(ctx, key, codeCollectFailure, err)
	}
	if err != nil {
		return w.abort(ctx, job, key, err)
	}
	repositories, err := api.PublicRepositories(ctx, key)
	if err != nil {
		return w.abort(ctx, job, key, err)
	}
	members, capped, err := api.PublicMemberCount(ctx, key, memberPages)
	if github.IsKind(err, github.KindUnauthorized) || github.IsKind(err, github.KindForbidden) {
		return w.cancel(ctx, key, codeCollectFailure, err)
	}
	if err != nil {
		return w.abort(ctx, job, key, err)
	}
	targets := collectionTargets(repositories, now)
	events, covered, err := collectEvents(ctx, api, targets, now)
	if err != nil {
		return w.abort(ctx, job, key, err)
	}
	scoreboards, err := w.score(ctx, org.Login, events, targets, now)
	if errors.Is(err, scorer.ErrInputTooLarge) || errors.Is(err, scorer.ErrOutputTooLarge) {
		return w.cancel(ctx, key, codeCollectFailure, err)
	}
	if err != nil {
		return w.abort(ctx, job, key, err)
	}
	overview, err := json.Marshal(buildOverview(org, covered, members, capped, events))
	if err != nil {
		return w.abort(ctx, job, key, err)
	}
	listed, err := json.Marshal(repositoryDocuments(repositories))
	if err != nil {
		return w.abort(ctx, job, key, err)
	}
	if err := publicreports.Finish(ctx, w.Pool, key, publicreports.Result{
		Login: org.Login, AccountID: org.ID, DataAsOf: now, PeriodStart: now.Add(-reportWindow), PeriodEnd: now,
		Overview: overview, Repositories: listed, Scoreboards: scoreboards,
	}); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return river.JobCancel(err)
		}
		return err
	}
	return nil
}

// score runs the scorer over the collected events with the default rules for the last 30 days.
func (w *Worker) score(ctx context.Context, org string, events []models.Contribution, targets []target, now time.Time) (json.RawMessage, error) {
	query, err := json.Marshal(map[string]any{"period": map[string]string{
		"kind": "preset", "preset": "last30_days", "as_of": now.Format(time.RFC3339Nano),
	}})
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string, len(targets))
	for _, t := range targets {
		names[t.ID] = t.FullName
	}
	input, err := w.Scorer.PrepareSignalsInput(ctx, org, query, events, names)
	if err != nil {
		return nil, err
	}
	result, err := w.Scorer.Calculate(ctx, input)
	if err != nil {
		return nil, err
	}
	// Public reports never carry teams, whatever the scorer returned.
	var boards map[string]json.RawMessage
	if err := json.Unmarshal(result, &boards); err != nil {
		return nil, fmt.Errorf("public report: decode scoreboards: %w", err)
	}
	boards["teams"] = json.RawMessage("[]")
	return json.Marshal(boards)
}

// cancel records a permanent failure and stops retries.
func (w *Worker) cancel(ctx context.Context, key, code string, cause error) error {
	if err := w.fail(ctx, key, code); err != nil && !errors.Is(err, store.ErrNotFound) {
		return errors.Join(cause, err)
	}
	return river.JobCancel(cause)
}

// abort snoozes on a rate limit and keeps collecting status until the final attempt fails.
func (w *Worker) abort(ctx context.Context, job *river.Job[queue.CollectPublicReport], key string, cause error) error {
	if ctx.Err() != nil {
		// A job that ran out of time must not leave the report collecting for good; a shutdown just retries.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			if err := w.fail(ctx, key, codeCollectFailure); err != nil {
				return errors.Join(ctx.Err(), err)
			}
		}
		return ctx.Err()
	}
	if apiErr, ok := errors.AsType[*github.APIError](cause); ok && apiErr.Kind == github.KindRateLimited {
		return river.JobSnooze(max(minSnooze, apiErr.RetryAfter))
	}
	if job == nil || job.Attempt >= job.MaxAttempts {
		if err := w.fail(ctx, key, codeCollectFailure); err != nil {
			return errors.Join(cause, err)
		}
	}
	return cause
}

// fail writes the failure even when the job context has ended.
func (w *Worker) fail(ctx context.Context, key, code string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), failureWriteTimeout)
	defer cancel()
	return publicreports.Fail(ctx, w.Pool, key, code)
}
