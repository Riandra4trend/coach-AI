package logx

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

const secretURL = "postgres://coach_app:hunter2@10.0.0.4:5432/coach"

func TestSensitiveKeysAreRedacted(t *testing.T) {
	logger, buffer := capture(Options{Env: EnvProduction})
	logger.Info("auth.event",
		"authorization", "Bearer abc123", "cookie", "coach_session=s3ss10n", "password", "hunter2",
		"refresh_token", "r-1", "csrf_token", "c-1", "client_secret", "cs-1", "GEMINI_API_KEY", "g-1",
		"args", []any{"player@example.com"}, "email", "coach@example.com", "input_tokens", 1200)
	line := lines(t, buffer)[0]
	for _, secret := range []string{"abc123", "s3ss10n", "hunter2", "r-1", "c-1", "cs-1", "g-1", "player@example.com", "coach@example.com"} {
		if strings.Contains(buffer.String(), secret) {
			t.Errorf("%s reached the log", secret)
		}
	}
	if line["password"] != Redacted || line["input_tokens"] != float64(1200) {
		t.Fatalf("token counts are not secrets: %v", line)
	}
}

func TestSecretsInsideValuesAreScrubbed(t *testing.T) {
	cases := []struct {
		value, mustLose, mustKeep string
	}{
		{"failed to connect to " + secretURL, "hunter2", "10.0.0.4:5432/coach"},
		{"Authorization: Bearer eyJhbGciOi.payload.sig", "eyJhbGciOi", "Bearer"},
		{"host=db user=app password=hunter2 sslmode=require", "hunter2", "sslmode=require"},
		{"x-api-key: k-123 rejected", "k-123", "rejected"},
		{`invalid input syntax for type uuid: "coach@example.com"`, "coach@example.com", "invalid input syntax"},
		{"call +62 812 3456 7890 now", "3456", "call"},
		{"call 0812-3456-7890 now", "3456", "now"},
	}
	for _, c := range cases {
		got := Scrub(c.value)
		if strings.Contains(got, c.mustLose) || !strings.Contains(got, c.mustKeep) {
			t.Errorf("%q became %q", c.value, got)
		}
	}
	for _, kept := range []string{"a0ec722d-f175-4e2c-b50f-b6d9a5373abf", "2026-10-12T08:00:00+07:00", "status 503 after 1500ms", ""} {
		if got := Scrub(kept); got != kept {
			t.Errorf("%q must stay readable, got %q", kept, got)
		}
	}
}

func TestErrorsAndURLValuesAreScrubbed(t *testing.T) {
	logger, buffer := capture(Options{Env: EnvProduction})
	parsed, err := url.Parse(secretURL)
	if err != nil {
		t.Fatal(err)
	}
	logger.Error("migrate.failed", KeyError, errors.New("connect "+secretURL), "target", parsed, "tags", []string{"x@example.com"})
	if strings.Contains(buffer.String(), "hunter2") || strings.Contains(buffer.String(), "x@example.com") {
		t.Fatalf("an error or URL value leaked a secret: %s", buffer.String())
	}
	if !strings.Contains(buffer.String(), "10.0.0.4:5432") {
		t.Fatalf("the host stays readable: %s", buffer.String())
	}
}

func TestConnectionURL(t *testing.T) {
	if got := ConnectionURL(secretURL); strings.Contains(got, "hunter2") || !strings.Contains(got, "10.0.0.4:5432") {
		t.Fatalf("got %q", got)
	}
	if ConnectionURL("host=db password=hunter2") != Redacted || ConnectionURL("::not a url") != Redacted {
		t.Fatal("anything that is not a URL is censored entirely")
	}
}
