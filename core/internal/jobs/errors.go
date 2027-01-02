package jobs

import (
	"context"
	"errors"
	"log/slog"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/upayanmazumder/gitorgasm/core/internal/github"
	githubcontributions "github.com/upayanmazumder/gitorgasm/core/internal/github/contributions"
)

// errorHandler logs each failed attempt at warning level, or error level on its last attempt, with a fixed code,
// the job kind and ID. The error text stays in the job's stored errors, not in the log.
type errorHandler struct{ log *slog.Logger }

func (h errorHandler) HandleError(ctx context.Context, job *rivertype.JobRow, err error) *river.ErrorHandlerResult {
	h.record(ctx, job, "job attempt failed", append([]any{"error_code", failureCode(err)}, failureDetail(err)...))
	return nil
}

func (h errorHandler) HandlePanic(ctx context.Context, job *rivertype.JobRow, _ any, _ string) *river.ErrorHandlerResult {
	h.record(ctx, job, "job attempt panicked", []any{"error_code", "panic"})
	return nil
}

func (h errorHandler) record(ctx context.Context, job *rivertype.JobRow, msg string, attrs []any) {
	level := slog.LevelWarn
	if job.Attempt >= job.MaxAttempts {
		level, msg = slog.LevelError, msg+"; no attempts left"
	}
	h.log.Log(ctx, level, msg, append([]any{"job_kind", job.Kind, "job_id", job.ID,
		"attempt", job.Attempt, "max_attempts", job.MaxAttempts}, attrs...)...)
}

// failureCode maps an attempt error to a fixed vocabulary; nothing from a response body or a message is kept.
func failureCode(err error) string {
	if _, ok := errors.AsType[*github.CredentialError](err); ok {
		return "github_credential"
	}
	if _, ok := errors.AsType[*github.BudgetError](err); ok {
		return "github_budget"
	}
	if api, ok := errors.AsType[*github.APIError](err); ok {
		switch api.Kind {
		case github.KindRateLimited:
			return "github_rate_limited"
		case github.KindTransient:
			return "github_unavailable"
		case github.KindUnauthorized, github.KindForbidden:
			return "github_forbidden"
		case github.KindNotFound:
			return "github_not_found"
		default:
			return "github_invalid"
		}
	}
	if _, ok := errors.AsType[*githubcontributions.InvalidObjectError](err); ok {
		return "invalid_object"
	}
	if _, ok := errors.AsType[*pgconn.PgError](err); ok {
		return "database_error"
	}
	if _, ok := errors.AsType[*river.UnknownJobKindError](err); ok {
		return "unknown_kind"
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "interrupted"
	}
	return "internal_error"
}

// failureDetail adds bounded fields: the GitHub route and status, or the SQLSTATE.
func failureDetail(err error) []any {
	if api, ok := errors.AsType[*github.APIError](err); ok {
		return []any{"github_operation", api.Operation, "github_status", api.Status}
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		return []any{"sqlstate", pg.Code}
	}
	return nil
}
