package config

import (
	"strings"
	"testing"
)

func minimalEnvironment(t *testing.T) {
	t.Helper()
	for key, value := range map[string]string{
		"APP_ENV": "development", "DATABASE_URL": "postgres://app@localhost/app", "PUBLIC_URL": "http://localhost:3000",
		"GOOGLE_CLIENT_ID": "", "GOOGLE_CLIENT_SECRET": "", "GEMINI_API_KEY": "", "TOKEN_ENCRYPTION_KEY": "",
		"S3_ACCESS_KEY": "", "S3_SECRET_KEY": "", "LOG_LEVEL": "", "LOG_FORMAT": "", "DEV_AUTH": "", "COOKIE_SECURE": "",
	} {
		t.Setenv(key, value)
	}
}

func TestLogSettingsAreValidated(t *testing.T) {
	minimalEnvironment(t)
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("LOG_FORMAT", "json")
	cfg, err := Load()
	if err != nil || cfg.LogLevel != "debug" || cfg.LogFormat != "json" {
		t.Fatalf("valid log settings load: %+v %v", cfg, err)
	}
	t.Setenv("LOG_LEVEL", "loud")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "LOG_LEVEL") {
		t.Fatalf("an unknown level stops startup with the setting named: %v", err)
	}
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("LOG_FORMAT", "xml")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "LOG_FORMAT") {
		t.Fatalf("an unknown format stops startup with the setting named: %v", err)
	}
}

func TestGapsNameTheMissingSettings(t *testing.T) {
	minimalEnvironment(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	missing := map[string]string{}
	for _, gap := range cfg.Gaps() {
		missing[gap.Feature] = strings.Join(gap.Keys, ",")
	}
	for _, feature := range []string{"google_sign_in", "google_calendar", "ai_assistant", "document_storage"} {
		if missing[feature] == "" {
			t.Errorf("%s should be reported as disabled: %v", feature, missing)
		}
	}
	if !strings.Contains(missing["ai_assistant"], "GEMINI_API_KEY") {
		t.Fatalf("the operator is told which setting to add: %v", missing)
	}
	cfg.GeminiAPIKey, cfg.S3AccessKey, cfg.S3SecretKey = "k", "a", "s"
	for _, gap := range cfg.Gaps() {
		if gap.Feature == "ai_assistant" || gap.Feature == "document_storage" {
			t.Fatalf("a configured feature is not a gap: %+v", gap)
		}
	}
}
