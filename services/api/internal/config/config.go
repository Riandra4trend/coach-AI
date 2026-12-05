package config

import (
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/football-coach-ai/api/internal/logx"
)

type Config struct {
	Env, Addr, PublicURL, DatabaseURL                                  string
	LogLevel, LogFormat                                                string
	GoogleClientID, GoogleClientSecret                                 string
	GeminiAPIKey, GeminiModel, GeminiEmbeddingModel, GeminiBaseURL     string
	GeminiLightModel                                                   string
	GeminiFallbackModels                                               []string
	ChromaURL, ChromaToken, ChromaTenant, ChromaDatabase, IndexVersion string
	S3Endpoint, S3AccessKey, S3SecretKey, S3Bucket, TokenEncryptionKey string
	EmbeddingDimensions, AIRequestsPerDay                              int
	CookieSecure, DevAuth, S3UseSSL                                    bool
}

func Load() (Config, error) {
	c := Config{
		Env: value("APP_ENV", "production"), Addr: value("API_ADDR", ":8080"),
		PublicURL: strings.TrimRight(value("PUBLIC_URL", "http://localhost:3000"), "/"), DatabaseURL: os.Getenv("DATABASE_URL"),
		GoogleClientID: os.Getenv("GOOGLE_CLIENT_ID"), GoogleClientSecret: os.Getenv("GOOGLE_CLIENT_SECRET"),
		GeminiAPIKey: os.Getenv("GEMINI_API_KEY"), GeminiModel: value("GEMINI_MODEL", "gemini-3.5-flash"),
		// Tried in order when the primary model is overloaded, rate limited or unavailable.
		GeminiLightModel:     value("GEMINI_LIGHT_MODEL", "gemini-3.1-flash-lite"),
		GeminiFallbackModels: splitList(value("GEMINI_FALLBACK_MODELS", "gemini-3-flash-preview,gemini-3.6-flash,gemini-3.1-flash-lite")),
		// Optional override for a corporate proxy or a contract-test double; empty means Google.
		GeminiBaseURL:        strings.TrimRight(os.Getenv("GEMINI_BASE_URL"), "/"),
		GeminiEmbeddingModel: value("GEMINI_EMBEDDING_MODEL", "gemini-embedding-001"),
		ChromaURL:            strings.TrimRight(value("CHROMA_URL", "http://chroma:8000"), "/"), ChromaToken: os.Getenv("CHROMA_TOKEN"),
		ChromaTenant: value("CHROMA_TENANT", "default_tenant"), ChromaDatabase: value("CHROMA_DATABASE", "default_database"), IndexVersion: value("INDEX_VERSION", "v1"),
		S3Endpoint: value("S3_ENDPOINT", "minio:9000"), S3AccessKey: os.Getenv("S3_ACCESS_KEY"), S3SecretKey: os.Getenv("S3_SECRET_KEY"), S3Bucket: value("S3_BUCKET", "coach-documents"),
		TokenEncryptionKey: os.Getenv("TOKEN_ENCRYPTION_KEY"),
		// Empty means the default for the environment: info and JSON in production, debug elsewhere.
		LogLevel: os.Getenv(logx.EnvKeyLevel), LogFormat: os.Getenv(logx.EnvKeyFormat),
	}
	var err error
	if c.LogLevel != "" {
		if _, err = logx.ParseLevel(c.LogLevel); err != nil {
			return c, err
		}
	}
	if c.LogFormat != "" {
		if _, err = logx.ParseFormat(c.LogFormat); err != nil {
			return c, err
		}
	}
	if c.EmbeddingDimensions, err = integer("EMBEDDING_DIMENSIONS", 768); err != nil {
		return c, err
	}
	if c.AIRequestsPerDay, err = integer("AI_REQUESTS_PER_DAY", 100); err != nil {
		return c, err
	}
	if c.CookieSecure, err = boolean("COOKIE_SECURE", c.Env != "development"); err != nil {
		return c, err
	}
	if c.DevAuth, err = boolean("DEV_AUTH", false); err != nil {
		return c, err
	}
	if c.S3UseSSL, err = boolean("S3_USE_SSL", false); err != nil {
		return c, err
	}
	if c.Env != "development" && c.Env != "production" && c.Env != "test" {
		return c, fmt.Errorf("APP_ENV must be development, test, or production")
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("DATABASE_URL is required")
	}
	u, e := url.Parse(c.PublicURL)
	if e != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return c, fmt.Errorf("PUBLIC_URL must be an absolute HTTP(S) origin")
	}
	if c.Env == "production" && (u.Scheme != "https" || !c.CookieSecure || c.DevAuth) {
		return c, fmt.Errorf("production requires HTTPS, secure cookies, and DEV_AUTH=false")
	}
	if c.DevAuth && c.Env != "development" {
		return c, fmt.Errorf("DEV_AUTH is permitted only in development")
	}
	if c.EmbeddingDimensions < 128 || c.EmbeddingDimensions > 3072 || c.AIRequestsPerDay < 1 {
		return c, fmt.Errorf("invalid embedding dimensions or daily AI budget")
	}
	if c.TokenEncryptionKey != "" {
		b, e := base64.StdEncoding.DecodeString(c.TokenEncryptionKey)
		if e != nil || len(b) != 32 {
			return c, fmt.Errorf("TOKEN_ENCRYPTION_KEY must be base64 of 32 random bytes")
		}
	}
	if (c.GoogleClientID == "") != (c.GoogleClientSecret == "") {
		return c, fmt.Errorf("set both GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET")
	}
	return c, nil
}

// Gap is an optional feature left switched off by missing settings. The variable names are
// written to the startup log for the operator; users only see that the feature is unavailable.
type Gap struct {
	Feature string
	Keys    []string
}

func (c Config) Gaps() []Gap {
	var gaps []Gap
	google := c.GoogleClientID != "" && c.GoogleClientSecret != ""
	if !google {
		gaps = append(gaps, Gap{"google_sign_in", []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET"}})
	}
	if !google || c.TokenEncryptionKey == "" {
		gaps = append(gaps, Gap{"google_calendar", []string{"GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "TOKEN_ENCRYPTION_KEY"}})
	}
	if c.GeminiAPIKey == "" {
		gaps = append(gaps, Gap{"ai_assistant", []string{"GEMINI_API_KEY"}})
	}
	if c.ChromaURL == "" {
		gaps = append(gaps, Gap{"semantic_search", []string{"CHROMA_URL"}})
	}
	if c.S3Endpoint == "" || c.S3Bucket == "" || c.S3AccessKey == "" || c.S3SecretKey == "" {
		gaps = append(gaps, Gap{"document_storage", []string{"S3_ENDPOINT", "S3_ACCESS_KEY", "S3_SECRET_KEY", "S3_BUCKET"}})
	}
	return gaps
}
func value(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func integer(key string, fallback int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, e := strconv.Atoi(v)
	if e != nil {
		return 0, fmt.Errorf("%s must be an integer", key)
	}
	return n, nil
}
func boolean(key string, fallback bool) (bool, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	b, e := strconv.ParseBool(v)
	if e != nil {
		return false, fmt.Errorf("%s must be true or false", key)
	}
	return b, nil
}

func splitList(raw string) []string {
	var items []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
