package logx

import (
	"context"
	"log/slog"
)

type demoted struct {
	slog.Handler
	below slog.Level
}

func Demote(handler slog.Handler, below slog.Level) slog.Handler {
	return demoted{Handler: handler, below: below}
}

func (h demoted) Enabled(ctx context.Context, level slog.Level) bool {
	return h.Handler.Enabled(ctx, h.levelOf(level))
}

func (h demoted) Handle(ctx context.Context, record slog.Record) error {
	record.Level = h.levelOf(record.Level)
	return h.Handler.Handle(ctx, record)
}

func (h demoted) WithAttrs(attrs []slog.Attr) slog.Handler {
	return demoted{Handler: h.Handler.WithAttrs(attrs), below: h.below}
}

func (h demoted) WithGroup(name string) slog.Handler {
	return demoted{Handler: h.Handler.WithGroup(name), below: h.below}
}

func (h demoted) levelOf(level slog.Level) slog.Level {
	if level < h.below {
		return slog.LevelDebug
	}
	return level
}
