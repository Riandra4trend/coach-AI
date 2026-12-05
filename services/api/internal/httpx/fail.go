package httpx

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/logx"
)

const (
	eventRequestFailed   = "http.request_failed"
	eventRequestRejected = "http.request_rejected"
	eventRequestCanceled = "http.request_canceled"
	keyStatus            = "status"
	keyCode              = "code"
	keyMethod            = "method"
	keyPath              = "path"
)

type Envelope struct {
	Error     string `json:"error"`
	Code      string `json:"code"`
	RequestID string `json:"request_id"`
	Field     string `json:"field,omitempty"`
}

func EnvelopeFor(ctx context.Context, err error) Envelope {
	return envelopeOf(ctx, apperr.From(err))
}

func Fail(w http.ResponseWriter, r *http.Request, err error) {
	failure := apperr.From(err)
	record(r, failure, err)
	JSON(w, failure.Status(), envelopeOf(r.Context(), failure))
}

func envelopeOf(ctx context.Context, failure *apperr.Error) Envelope {
	return Envelope{Error: failure.Message, Code: failure.Code, RequestID: logx.RequestID(ctx), Field: failure.Field}
}

func record(r *http.Request, failure *apperr.Error, err error) {
	status := failure.Status()
	attrs := []any{keyStatus, status, keyCode, failure.Code, keyMethod, r.Method, keyPath, r.URL.Path, logx.KeyError, err}
	switch {
	case status >= http.StatusInternalServerError:
		slog.ErrorContext(r.Context(), eventRequestFailed, attrs...)
	case status == apperr.StatusClientClosed:
		slog.InfoContext(r.Context(), eventRequestCanceled, attrs...)
	default:
		slog.DebugContext(r.Context(), eventRequestRejected, attrs...)
	}
}
