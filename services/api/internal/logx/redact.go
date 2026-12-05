package logx

import (
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
)

const (
	Redacted      = "[redacted]"
	RedactedEmail = "[redacted-email]"
	RedactedPhone = "[redacted-phone]"
)

var containsSensitive = []string{
	"password", "passwd", "secret", "apikey", "authorization", "cookie", "credential", "privatekey",
	"connectionstring", "email", "phone",
}

var suffixSensitive = []string{"token", "pwd"}

var exactSensitive = map[string]bool{
	"dsn": true, "args": true, "arguments": true, "params": true, "parameters": true, "sqlargs": true, "bindargs": true,
}

var builtinKeys = map[string]bool{slog.TimeKey: true, slog.LevelKey: true, slog.SourceKey: true}

var (
	urlCredentials = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.\-]*://)[^/\s@]*@`)
	bearerToken    = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9\-._~+/]+=*`)
	keyValueSecret = regexp.MustCompile(`(?i)\b([a-z0-9_\-]*?(?:password|passwd|pwd|secret|token|api[_\-]?key))(\s*[=:]\s*)("[^"]*"|'[^']*'|[^\s,;&"']+)`)
	emailAddress   = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	phoneNumber    = regexp.MustCompile(`\+\d[\d\s().\-]{6,}\d|\b0\d{2,4}[\s.\-]\d{3,4}[\s.\-]?\d{3,5}\b`)
	wholeUUID      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func Redact(groups []string, attr slog.Attr) slog.Attr {
	if len(groups) == 0 && builtinKeys[attr.Key] {
		return attr
	}
	if sensitiveKey(attr.Key) {
		return slog.String(attr.Key, Redacted)
	}
	switch attr.Value.Kind() {
	case slog.KindString:
		return slog.String(attr.Key, Scrub(attr.Value.String()))
	case slog.KindAny:
		return redactAny(attr)
	}
	return attr
}

func Scrub(value string) string {
	if value == "" || wholeUUID.MatchString(value) {
		return value
	}
	if strings.Contains(value, "://") {
		value = urlCredentials.ReplaceAllString(value, "${1}"+Redacted+"@")
	}
	value = bearerToken.ReplaceAllString(value, "${1}"+Redacted)
	value = keyValueSecret.ReplaceAllString(value, "${1}${2}"+Redacted)
	if strings.Contains(value, "@") {
		value = emailAddress.ReplaceAllString(value, RedactedEmail)
	}
	if strings.ContainsAny(value, "0123456789") {
		value = phoneNumber.ReplaceAllString(value, RedactedPhone)
	}
	return value
}

func ConnectionURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return Redacted
	}
	return parsed.Redacted()
}

func sensitiveKey(key string) bool {
	normalized := strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(strings.ToLower(key))
	if exactSensitive[normalized] {
		return true
	}
	for _, fragment := range containsSensitive {
		if strings.Contains(normalized, fragment) {
			return true
		}
	}
	for _, suffix := range suffixSensitive {
		if strings.HasSuffix(normalized, suffix) {
			return true
		}
	}
	return false
}

func redactAny(attr slog.Attr) slog.Attr {
	switch value := attr.Value.Any().(type) {
	case error:
		return slog.String(attr.Key, Scrub(value.Error()))
	case *url.URL:
		return slog.String(attr.Key, Scrub(value.Redacted()))
	case []string:
		scrubbed := make([]string, len(value))
		for index, item := range value {
			scrubbed[index] = Scrub(item)
		}
		return slog.Any(attr.Key, scrubbed)
	case fmt.Stringer:
		return slog.String(attr.Key, Scrub(value.String()))
	}
	return attr
}
