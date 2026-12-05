package logx

import (
	"log/slog"
	"sync"
	"time"
)

const throttleCapacity = 1024

type Throttle struct {
	every time.Duration
	now   func() time.Time
	mu    sync.Mutex
	last  map[string]time.Time
}

func NewThrottle(every time.Duration) *Throttle {
	return &Throttle{every: every, now: time.Now, last: map[string]time.Time{}}
}

func (t *Throttle) Allow(key string) bool {
	now := t.now()
	t.mu.Lock()
	defer t.mu.Unlock()
	if previous, seen := t.last[key]; seen && now.Sub(previous) < t.every {
		return false
	}
	if len(t.last) >= throttleCapacity {
		t.last = map[string]time.Time{}
	}
	t.last[key] = now
	return true
}

func (t *Throttle) Level(key string, loud slog.Level) slog.Level {
	if t.Allow(key) {
		return loud
	}
	return slog.LevelDebug
}
