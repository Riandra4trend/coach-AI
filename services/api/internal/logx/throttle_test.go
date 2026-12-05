package logx

import (
	"fmt"
	"log/slog"
	"testing"
	"time"
)

func TestThrottleAllowsOncePerWindowAndKey(t *testing.T) {
	now := time.Date(2026, 10, 12, 8, 0, 0, 0, time.UTC)
	throttle := NewThrottle(time.Minute)
	throttle.now = func() time.Time { return now }
	if !throttle.Allow("chroma") || throttle.Allow("chroma") || !throttle.Allow("gemini") {
		t.Fatal("the first line per key passes and repeats inside the window do not")
	}
	now = now.Add(time.Minute)
	if !throttle.Allow("chroma") {
		t.Fatal("a line passes again once the window has passed")
	}
	if throttle.Level("chroma", slog.LevelWarn) != slog.LevelDebug {
		t.Fatal("a throttled repeat is demoted to debug")
	}
	if throttle.Level("storage", slog.LevelWarn) != slog.LevelWarn {
		t.Fatal("a new key keeps its level")
	}
}

func TestThrottleStaysBounded(t *testing.T) {
	throttle := NewThrottle(time.Hour)
	for index := 0; index < throttleCapacity+10; index++ {
		throttle.Allow(fmt.Sprint(index))
	}
	if len(throttle.last) > throttleCapacity {
		t.Fatalf("the key map is bounded, has %d", len(throttle.last))
	}
}
