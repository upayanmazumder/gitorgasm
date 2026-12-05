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

var errAlreadyScored = errors.New("generation already scored or not eligible for this job")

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
		if state.InputProvisional || state.ScoredGeneration >= generation {
			return errAlreadyScored
		}
		if state.DataAsOf == nil {
			return errAlreadyScored
		}
		input, err = prepareDefaultInput(ctx, tx, w.Scorer, id, *state.DataAsOf)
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

func prepareDefaultInput(ctx context.Context, tx pgx.Tx, runner *scorer.Runner, id int64, asOf time.Time) (*scorer.Input, error) {
	login, err := tenancy.WorkerInstallationLogin(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	rules, err := scores.WorkerActiveRules(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	type period struct {
		Kind   string `json:"kind"`
		Preset string `json:"preset"`
		AsOf   string `json:"as_of"`
	}
	query, err := json.Marshal(struct {
		Period period          `json:"period"`
		Rules  json.RawMessage `json:"rules,omitempty"`
	}{period{Kind: "preset", Preset: "last30_days", AsOf: asOf.UTC().Format(time.RFC3339)}, rules})
	if err != nil {
		return nil, err
	}
	return runner.PrepareWorkerInput(ctx, tx, id, login, query)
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
		if state.InputProvisional || state.Generation == 0 || state.ScoredGeneration >= state.Generation {
			return nil
		}
		_, err = client.InsertTx(ctx, tx, queue.ScoreOrganization{InstallationID: id, Generation: state.Generation}, nil)
		return err
	})
}
