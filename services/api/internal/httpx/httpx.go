package httpx

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/messages"
)

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// Decode reads exactly one JSON value. A malformed body is answered here with a message that
// names the problem (and the field, when there is one) without echoing the decoder's internals.
func Decode(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		Fail(w, r, DecodeError(err))
		return false
	}
	if err := d.Decode(new(any)); err != io.EOF {
		Fail(w, r, apperr.WrapCoded(apperr.KindValidation, CodeInvalidJSON, messages.BodyMultipleValues, err))
		return false
	}
	return true
}

// Deadline bounds how long a request may work. The web proxy stops waiting for response headers
// after 300 seconds, so AI calls that retry across models must finish, or fail with a message,
// before then.
func Deadline(limit time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), limit)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
