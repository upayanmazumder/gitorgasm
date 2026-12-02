package ingest

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/contributions"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

func (w *Worker) ingest(ctx context.Context, conn *pgxpool.Conn, id int64) error {
	started := w.Now().UTC()
	var run *contributions.ContributionRun
	err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		if _, err := tenancy.WorkerInstallationLogin(ctx, tx, id); err != nil {
			return err
		}
		kind, err := contributions.PendingRunKind(ctx, tx, id)
		if err != nil {
			return err
		}
		if kind == "scoped" {
			return river.JobSnooze(time.Minute)
		}
		run, err = contributions.OpenContributionRun(ctx, tx, id, started)
		if err != nil || run != nil {
			return err
		}
		last, err := contributions.LastIngestion(ctx, tx, id)
		if err != nil {
			return err
		}
		version, err := contributions.IngestionInputVersion(ctx, tx, id)
		if err != nil {
			return err
		}
		dayStart := started.Truncate(24 * time.Hour)
		if version == contributions.InputVersion && last != nil && !last.Before(dayStart) {
			return nil
		}
		run, err = contributions.BeginContributionRun(ctx, tx, id, started)
		return err
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil || run == nil {
		return err
	}

	var cursor *tenancy.RepoCursor
	for {
		var repos []tenancy.Repository
		err := execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
			var err error
			repos, err = tenancy.WorkerListRepositories(ctx, tx, id, cursor, 100)
			return err
		})
		if err != nil {
			return err
		}
		for _, repo := range repos {
			if w.Now().Sub(started) > ingestBudget {
				return river.JobSnooze(time.Second)
			}
			if err := w.ingestRepository(ctx, conn, id, run, repo, started.Add(ingestBudget)); err != nil {
				return err
			}
		}
		if len(repos) < 100 {
			break
		}
		end := repos[len(repos)-1]
		cursor = &tenancy.RepoCursor{Name: strings.ToLower(end.Name), ID: end.GitHubID}
	}
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return execution.WithWorkerConn(ctx, conn, id, func(tx pgx.Tx) error {
		generation, err := contributions.PublishContributionRun(ctx, tx, run.ID, id)
		if err != nil {
			return err
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: generation}, nil)
		return err
	})
}
