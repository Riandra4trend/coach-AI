package logx

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

const (
	testService = "api"
	testVersion = "1.2.3"
)

func capture(options Options) (*slog.Logger, *bytes.Buffer) {
	var buffer bytes.Buffer
	options.Service, options.Version, options.Writer = testService, testVersion, &buffer
	return New(options), &buffer
}

func lines(t *testing.T, buffer *bytes.Buffer) []map[string]any {
	t.Helper()
	var parsed []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(buffer.String()), "\n") {
		if raw == "" {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Fatalf("not a JSON line: %q", raw)
		}
		parsed = append(parsed, line)
	}
	return parsed
}

func TestProductionWritesJSONWithBaseFieldsAtInfo(t *testing.T) {
	logger, buffer := capture(Options{Env: EnvProduction})
	logger.Debug("http.debug_only")
	logger.Info("http.request", "status", 200)
	got := lines(t, buffer)
	if len(got) != 1 {
		t.Fatalf("debug is off in production, got %d lines", len(got))
	}
	line := got[0]
	if line["msg"] != "http.request" || line["level"] != "INFO" || line[KeyService] != testService ||
		line[KeyEnv] != EnvProduction || line[KeyVersion] != testVersion || line["status"] != float64(200) {
		t.Fatalf("unexpected line %v", line)
	}
}

func TestLevelAndFormatFollowTheEnvironmentAndOverrides(t *testing.T) {
	logger, buffer := capture(Options{Env: EnvDevelopment})
	logger.Debug("dev.debug")
	if !strings.Contains(buffer.String(), "msg=dev.debug") {
		t.Fatalf("development is readable text at debug: %q", buffer.String())
	}
	logger, buffer = capture(Options{Env: EnvDevelopment, Level: "warn", Format: FormatJSON})
	logger.Info("dev.info")
	logger.Warn("dev.warn")
	if got := lines(t, buffer); len(got) != 1 || got[0]["msg"] != "dev.warn" {
		t.Fatalf("LOG_LEVEL=warn keeps only warnings, got %v", got)
	}
	logger, buffer = capture(Options{Env: EnvProduction, Level: "not-a-level"})
	logger.Debug("prod.debug")
	if buffer.Len() != 0 {
		t.Fatal("an invalid level falls back to the environment default")
	}
}

func TestParseLevelAndFormat(t *testing.T) {
	for _, value := range []string{"trace", "debug", "INFO", "warn", "error", "fatal"} {
		if _, err := ParseLevel(value); err != nil {
			t.Errorf("%s: %v", value, err)
		}
	}
	if _, err := ParseLevel("verbose"); err == nil || !strings.Contains(err.Error(), EnvKeyLevel) {
		t.Fatalf("an unknown level names the setting: %v", err)
	}
	if format, err := ParseFormat(" JSON "); err != nil || format != FormatJSON {
		t.Fatalf("json: %q %v", format, err)
	}
	if _, err := ParseFormat("xml"); err == nil {
		t.Fatal("xml is not a format")
	}
	if DefaultLevel(EnvProduction) != slog.LevelInfo || DefaultLevel("test") != slog.LevelDebug {
		t.Fatal("info in production, debug elsewhere")
	}
}

func TestContextAddsRequestAndIdentity(t *testing.T) {
	logger, buffer := capture(Options{Env: EnvProduction})
	request := WithRequestID(context.Background(), "req-12345678")
	inner := WithIdentity(request, "org-1", "")
	WithIdentity(inner, "", "user-1")
	logger.InfoContext(request, "http.request")
	logger.InfoContext(context.Background(), "worker.started")
	got := lines(t, buffer)
	if got[0][KeyRequestID] != "req-12345678" || got[0][KeyOrgID] != "org-1" || got[0][KeyUserID] != "user-1" {
		t.Fatalf("identity set inside the request reaches its outer log line: %v", got[0])
	}
	if _, present := got[1][KeyRequestID]; present {
		t.Fatalf("a line without a request has no request id: %v", got[1])
	}
	if RequestID(request) != "req-12345678" || RequestID(context.Background()) != "" {
		t.Fatal("RequestID reads the id back")
	}
	detached := WithIdentity(context.Background(), "org-2", "")
	logger.InfoContext(detached, "knowledge.ingest_failed")
	if line := lines(t, buffer)[2]; line[KeyOrgID] != "org-2" {
		t.Fatalf("a job context gains an identity without a request: %v", line)
	}
}

func TestSetupInstallsTheDefaultLogger(t *testing.T) {
	previous := slog.Default()
	defer slog.SetDefault(previous)
	var buffer bytes.Buffer
	Setup(Options{Service: testService, Env: EnvProduction, Version: testVersion, Writer: &buffer})
	slog.Info("api.listening", "password", "hunter2")
	if !strings.Contains(buffer.String(), `"service":"api"`) || strings.Contains(buffer.String(), "hunter2") {
		t.Fatalf("the default logger is the redacting JSON logger: %q", buffer.String())
	}
	options := FromEnv(testService, testVersion)
	if options.Service != testService || options.Env == "" || options.Writer == nil {
		t.Fatalf("FromEnv fills every option: %+v", options)
	}
}
