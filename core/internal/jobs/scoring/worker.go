package scoring

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/queue"
	"github.com/upayanmazumder/gitorgasm/core/internal/scorer"
	"github.com/upayanmazumder/gitorgasm/core/internal/store"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/scores"
	"github.com/upayanmazumder/gitorgasm/core/internal/store/tenancy"
)

type Worker struct {
	river.WorkerDefaults[queue.ScoreOrganization]
	Pool   *pgxpool.Pool
	Scorer *scorer.Runner
}

const scoreJobStatementTimeout = 5 * time.Minute

var errAlreadyScored = errors.New("generation already scored")

func (w *Worker) Timeout(*river.Job[queue.ScoreOrganization]) time.Duration {
	return queue.ScoringTimeout
}

func (w *Worker) Work(ctx context.Context, job *river.Job[queue.ScoreOrganization]) error {
	id, generation := job.Args.InstallationID, job.Args.Generation
	var result json.RawMessage
	var input *scorer.Input
	defer func() {
		if input != nil {
			_ = input.Close()
		}
	}()
	err := scorer.ReadOnlyWorker(ctx, w.Pool, id, scoreJobStatementTimeout, func(tx pgx.Tx) error {
		state, err := scores.WorkerScoringState(ctx, tx, id)
		if err != nil {
			return err
		}
		if state.Generation != generation {
			return scores.ErrStaleGeneration
		}
		if state.ScoredGeneration >= generation {
			return errAlreadyScored
		}
		login, err := tenancy.WorkerInstallationLogin(ctx, tx, id)
		if err != nil {
			return err
		}
		rules, err := scores.WorkerActiveRules(ctx, tx, id)
		if err != nil {
			return err
		}
		query, err := json.Marshal(struct {
			Rules json.RawMessage `json:"rules,omitempty"`
		}{rules})
		if err != nil {
			return err
		}
		input, err = w.Scorer.PrepareWorkerInput(ctx, tx, id, login, query)
		return err
	})
	if errors.Is(err, errAlreadyScored) {
		return nil
	}
	if errors.Is(err, store.ErrNotFound) {
		return river.JobCancel(err)
	}
	if errors.Is(err, scores.ErrStaleGeneration) {
		return w.ensureCurrent(ctx, id)
	}
	if err != nil {
		return err
	}
	result, err = w.Scorer.Calculate(ctx, input)
	if err != nil {
		return err
	}
	err = store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
		return scores.StoreWorkerSnapshot(ctx, tx, id, generation, "default", result, true)
	})
	if errors.Is(err, scores.ErrStaleGeneration) {
		return w.ensureCurrent(ctx, id)
	}
	return err
}

func (w *Worker) ensureCurrent(ctx context.Context, id int64) error {
	client, err := execution.InsertClient(ctx, w.Pool)
	if err != nil {
		return err
	}
	return store.WithWorker(ctx, w.Pool, id, func(tx pgx.Tx) error {
		state, err := scores.WorkerScoringState(ctx, tx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if state.Generation == 0 || state.ScoredGeneration >= state.Generation {
			return nil
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: state.Generation}, nil)
		return err
	})
}
