package jobs

import (
	"context"
	"errors"
	"log/slog"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/jobs/internal/execution"
)

// cancelLogger logs each canceled job once at warning level with a fixed code, the job kind and ID, because
// River neither logs a canceled job at info level nor calls the error handler for it. A worker that already
// logged the reason marks its cancel with execution.LoggedCancel.
type cancelLogger struct {
	river.MiddlewareDefaults
	log *slog.Logger
}

var _ rivertype.WorkerMiddleware = &cancelLogger{}

func (m *cancelLogger) Work(ctx context.Context, job *rivertype.JobRow, doInner func(context.Context) error) error {
	err := doInner(ctx)
	if _, canceled := errors.AsType[*rivertype.JobCancelError](err); canceled && !execution.CancelLogged(err) {
		m.log.WarnContext(ctx, "job canceled", "job_kind", job.Kind, "job_id", job.ID, "error_code", failureCode(err))
	}
	return err
}

// jobLogging returns the error handler and middleware that log failed and canceled jobs, or none without a logger.
func jobLogging(log *slog.Logger) (river.ErrorHandler, []rivertype.Middleware) {
	if log == nil {
		return nil, nil
	}
	return errorHandler{log: log}, []rivertype.Middleware{&cancelLogger{log: log}}
}
