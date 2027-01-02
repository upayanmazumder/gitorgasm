package obs

import (
	"context"
	"log/slog"
	"strings"
)

// QuietRiverHandler drops River's routine producer and maintenance chatter below warning level, and River's
// own failed-attempt and cancel records, which carry the raw error text: the worker's error handler and cancel
// middleware log those jobs with fixed codes. A rescuer pass that discarded jobs is raised to a warning.
func QuietRiverHandler(h slog.Handler) slog.Handler { return quietRiver{h} }

type quietRiver struct{ slog.Handler }

func (q quietRiver) Enabled(ctx context.Context, l slog.Level) bool {
	// A rescuer summary is written at info level and may be raised.
	return q.Handler.Enabled(ctx, l) || (l == slog.LevelInfo && q.Handler.Enabled(ctx, slog.LevelWarn))
}

func (q quietRiver) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < slog.LevelWarn {
		switch {
		case strings.HasPrefix(r.Message, "maintenance.JobRescuer:") && rescuerDiscarded(r):
			r = r.Clone()
			r.Level = slog.LevelWarn
		case strings.HasPrefix(r.Message, "producer:") || strings.HasPrefix(r.Message, "maintenance."),
			strings.HasSuffix(r.Message, ": Job errored"), strings.HasSuffix(r.Message, ": Job errored; retrying"),
			strings.HasSuffix(r.Message, ": Job panicked"), strings.HasSuffix(r.Message, ": Job cancelled explicitly"):
			return nil
		}
	}
	if !q.Handler.Enabled(ctx, r.Level) {
		return nil
	}
	return q.Handler.Handle(ctx, r)
}

// rescuerDiscarded reports a rescuer pass that discarded at least one job that ran out of attempts.
func rescuerDiscarded(r slog.Record) bool {
	discarded := false
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "num_jobs_discarded" {
			discarded = a.Value.Kind() == slog.KindInt64 && a.Value.Int64() > 0
			return false
		}
		return true
	})
	return discarded
}

func (q quietRiver) WithAttrs(a []slog.Attr) slog.Handler { return quietRiver{q.Handler.WithAttrs(a)} }
func (q quietRiver) WithGroup(n string) slog.Handler      { return quietRiver{q.Handler.WithGroup(n)} }
