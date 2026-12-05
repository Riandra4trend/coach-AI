package httpx

import (
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/messages"
)

const (
	HeaderRequestID = "X-Request-Id"
	eventRequest    = "http.request"
	eventPanic      = "http.panic"
	keyRoute        = "route"
	keyDurationMS   = "duration_ms"
	keyBytes        = "bytes"
	keyPanic        = "panic"
	keyStack        = "stack"
)

var inboundRequestID = regexp.MustCompile(`^[A-Za-z0-9._:\-]{8,128}$`)

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(HeaderRequestID)
		if !inboundRequestID.MatchString(id) {
			id = uuid.NewString()
		}
		w.Header().Set(HeaderRequestID, id)
		next.ServeHTTP(w, r.WithContext(logx.WithRequestID(r.Context(), id)))
	})
}

func AccessLog(quiet ...string) func(http.Handler) http.Handler {
	probes := make(map[string]bool, len(quiet))
	for _, path := range quiet {
		probes[path] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			started := time.Now()
			recorder := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(recorder, r)
			level := slog.LevelInfo
			if probes[r.URL.Path] {
				level = slog.LevelDebug
			}
			slog.LogAttrs(r.Context(), level, eventRequest,
				slog.String(keyMethod, r.Method),
				slog.String(keyRoute, routePattern(r)),
				slog.String(keyPath, r.URL.Path),
				slog.Int(keyStatus, statusOf(recorder)),
				slog.Int64(keyDurationMS, time.Since(started).Milliseconds()),
				slog.Int(keyBytes, recorder.BytesWritten()))
		})
	}
}

func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			recovered := recover()
			if recovered == nil {
				return
			}
			if recovered == http.ErrAbortHandler {
				panic(recovered)
			}
			slog.ErrorContext(r.Context(), eventPanic, keyPanic, fmt.Sprint(recovered), keyStack, string(debug.Stack()))
			if headersSent(w) {
				return
			}
			failure := apperr.New(apperr.KindInternal, messages.Internal)
			JSON(w, failure.Status(), envelopeOf(r.Context(), failure))
		}()
		next.ServeHTTP(w, r)
	})
}

func routePattern(r *http.Request) string {
	if route := chi.RouteContext(r.Context()); route != nil {
		return route.RoutePattern()
	}
	return ""
}

func statusOf(recorder middleware.WrapResponseWriter) int {
	if status := recorder.Status(); status != 0 {
		return status
	}
	return http.StatusOK
}

func headersSent(w http.ResponseWriter) bool {
	recorder, wrapped := w.(middleware.WrapResponseWriter)
	return wrapped && recorder.Status() != 0
}
