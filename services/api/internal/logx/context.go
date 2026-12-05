package logx

import (
	"context"
	"log/slog"
	"sync"
)

const (
	KeyRequestID = "request_id"
	KeyOrgID     = "org_id"
	KeyUserID    = "user_id"
)

type scopeKey struct{}

type scope struct {
	requestID string
	mu        sync.RWMutex
	orgID     string
	userID    string
}

func WithRequestID(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, scopeKey{}, &scope{requestID: requestID})
}

func RequestID(ctx context.Context) string {
	if current := scopeOf(ctx); current != nil {
		return current.requestID
	}
	return ""
}

func WithIdentity(ctx context.Context, orgID, userID string) context.Context {
	current := scopeOf(ctx)
	if current == nil {
		current = &scope{}
		ctx = context.WithValue(ctx, scopeKey{}, current)
	}
	current.mu.Lock()
	defer current.mu.Unlock()
	if orgID != "" {
		current.orgID = orgID
	}
	if userID != "" {
		current.userID = userID
	}
	return ctx
}

func scopeOf(ctx context.Context) *scope {
	if ctx == nil {
		return nil
	}
	current, _ := ctx.Value(scopeKey{}).(*scope)
	return current
}

func (s *scope) attrs() []slog.Attr {
	s.mu.RLock()
	defer s.mu.RUnlock()
	attrs := make([]slog.Attr, 0, 3)
	for _, field := range []slog.Attr{
		slog.String(KeyRequestID, s.requestID), slog.String(KeyOrgID, s.orgID), slog.String(KeyUserID, s.userID),
	} {
		if field.Value.String() != "" {
			attrs = append(attrs, field)
		}
	}
	return attrs
}

type contextHandler struct{ slog.Handler }

func (h contextHandler) Handle(ctx context.Context, record slog.Record) error {
	if current := scopeOf(ctx); current != nil {
		record.AddAttrs(current.attrs()...)
	}
	return h.Handler.Handle(ctx, record)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}
