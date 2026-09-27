package httpx

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func Error(w http.ResponseWriter, status int, message string) {
	JSON(w, status, map[string]string{"error": message})
}
func Decode(w http.ResponseWriter, r *http.Request, value any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(value); err != nil {
		Error(w, 400, "Invalid JSON request: "+err.Error())
		return false
	}
	if err := d.Decode(new(any)); err != io.EOF {
		Error(w, 400, "Request must contain a single JSON value")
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
