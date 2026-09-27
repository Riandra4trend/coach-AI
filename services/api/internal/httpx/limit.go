package httpx

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// RateLimit is a per-client token bucket. It protects the API from a single noisy client;
// per-organization AI budgets and database constraints remain the authoritative limits.
type RateLimit struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	rate    float64
	burst   float64
}

type bucket struct {
	tokens float64
	seen   time.Time
}

func NewRateLimit(perMinute, burst int) *RateLimit {
	return &RateLimit{buckets: map[string]*bucket{}, rate: float64(perMinute) / 60, burst: float64(burst)}
}

func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (l *RateLimit) allow(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) > 10000 {
		for id, item := range l.buckets {
			if now.Sub(item.seen) > 10*time.Minute {
				delete(l.buckets, id)
			}
		}
	}
	item, known := l.buckets[key]
	if !known {
		item = &bucket{tokens: l.burst, seen: now}
		l.buckets[key] = item
	}
	item.tokens = min(l.burst, item.tokens+now.Sub(item.seen).Seconds()*l.rate)
	item.seen = now
	if item.tokens < 1 {
		return false
	}
	item.tokens--
	return true
}

func (l *RateLimit) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !l.allow(clientKey(r)) {
			w.Header().Set("Retry-After", "30")
			Error(w, http.StatusTooManyRequests, "Too many requests from this client. Wait a moment and retry.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
