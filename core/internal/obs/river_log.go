package obs

import (
	"context"
	"log/slog"
	"strings"
)

// QuietRiverHandler drops River's routine producer and maintenance chatter below warning level.
func QuietRiverHandler(h slog.Handler) slog.Handler { return quietRiver{h} }

type quietRiver struct{ slog.Handler }

func (q quietRiver) Enabled(ctx context.Context, l slog.Level) bool { return q.Handler.Enabled(ctx, l) }

func (q quietRiver) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < slog.LevelWarn && (strings.HasPrefix(r.Message, "producer:") || strings.HasPrefix(r.Message, "maintenance.")) {
		return nil
	}
	return q.Handler.Handle(ctx, r)
}

func (q quietRiver) WithAttrs(a []slog.Attr) slog.Handler { return quietRiver{q.Handler.WithAttrs(a)} }
func (q quietRiver) WithGroup(n string) slog.Handler      { return quietRiver{q.Handler.WithGroup(n)} }
