package logx

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

const (
	EnvProduction  = "production"
	EnvDevelopment = "development"
	FormatJSON     = "json"
	FormatText     = "text"
	KeyService     = "service"
	KeyEnv         = "env"
	KeyVersion     = "version"
	KeyError       = "error"
	EnvKeyAppEnv   = "APP_ENV"
	EnvKeyLevel    = "LOG_LEVEL"
	EnvKeyFormat   = "LOG_FORMAT"
	levelTrace     = "trace"
	levelFatal     = "fatal"
)

var namedLevels = map[string]slog.Level{
	levelTrace: slog.LevelDebug - 4,
	levelFatal: slog.LevelError + 4,
}

type Options struct {
	Service string
	Env     string
	Version string
	Level   string
	Format  string
	Writer  io.Writer
}

func FromEnv(service, version string) Options {
	env := os.Getenv(EnvKeyAppEnv)
	if env == "" {
		env = EnvProduction
	}
	return Options{
		Service: service, Env: env, Version: version,
		Level: os.Getenv(EnvKeyLevel), Format: os.Getenv(EnvKeyFormat), Writer: os.Stdout,
	}
}

func ParseLevel(value string) (slog.Level, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if level, named := namedLevels[normalized]; named {
		return level, nil
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(normalized)); err != nil {
		return slog.LevelInfo, fmt.Errorf("%s must be one of trace, debug, info, warn, error or fatal", EnvKeyLevel)
	}
	return level, nil
}

func ParseFormat(value string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if normalized == FormatJSON || normalized == FormatText {
		return normalized, nil
	}
	return "", fmt.Errorf("%s must be json or text", EnvKeyFormat)
}

func DefaultLevel(env string) slog.Level {
	if env == EnvProduction {
		return slog.LevelInfo
	}
	return slog.LevelDebug
}

func New(options Options) *slog.Logger {
	writer := options.Writer
	if writer == nil {
		writer = os.Stdout
	}
	handlerOptions := &slog.HandlerOptions{Level: levelOf(options), ReplaceAttr: Redact}
	var handler slog.Handler = slog.NewJSONHandler(writer, handlerOptions)
	if formatOf(options) == FormatText {
		handler = slog.NewTextHandler(writer, handlerOptions)
	}
	return slog.New(contextHandler{handler}).With(KeyService, options.Service, KeyEnv, options.Env, KeyVersion, options.Version)
}

func Setup(options Options) *slog.Logger {
	logger := New(options)
	slog.SetDefault(logger)
	return logger
}

func levelOf(options Options) slog.Level {
	if options.Level == "" {
		return DefaultLevel(options.Env)
	}
	level, err := ParseLevel(options.Level)
	if err != nil {
		return DefaultLevel(options.Env)
	}
	return level
}

func formatOf(options Options) string {
	if format, err := ParseFormat(options.Format); err == nil {
		return format
	}
	if options.Env == EnvDevelopment {
		return FormatText
	}
	return FormatJSON
}
