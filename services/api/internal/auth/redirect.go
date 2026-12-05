package auth

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/football-coach-ai/api/internal/logx"
)

const (
	QueryAuthError     = "auth_error"
	QueryCalendarError = "calendar_error"
	QueryRequestID     = "request_id"
)

const (
	RedirectNotConfigured   = "not_configured"
	RedirectUnavailable     = "unavailable"
	RedirectCancelled       = "cancelled"
	RedirectProviderError   = "provider_error"
	RedirectIncomplete      = "incomplete"
	RedirectExpired         = "expired"
	RedirectExchangeFailed  = "exchange_failed"
	RedirectIdentityInvalid = "identity_invalid"
	RedirectWrongAccount    = "wrong_account"
	RedirectNoRefreshToken  = "no_refresh_token"
	RedirectServerError     = "server_error"
)

const (
	keyReason           = "reason"
	providerDenied      = "access_denied"
	providerErrorFormat = "provider returned error %q"
	maxProviderError    = 64
)

var redirectLevels = map[string]slog.Level{
	RedirectServerError:  slog.LevelError,
	RedirectCancelled:    slog.LevelInfo,
	RedirectIncomplete:   slog.LevelInfo,
	RedirectExpired:      slog.LevelInfo,
	RedirectWrongAccount: slog.LevelInfo,
}

func FailRedirect(w http.ResponseWriter, r *http.Request, target, param, event, code string, cause error) {
	logRedirect(r.Context(), event, code, cause)
	query := url.Values{}
	query.Set(param, code)
	if id := logx.RequestID(r.Context()); id != "" {
		query.Set(QueryRequestID, id)
	}
	http.Redirect(w, r, target+"?"+query.Encode(), http.StatusSeeOther)
}

func ProviderFailure(value string) (string, error) {
	code := RedirectProviderError
	if value == providerDenied {
		code = RedirectCancelled
	}
	runes := []rune(value)
	if len(runes) > maxProviderError {
		value = string(runes[:maxProviderError])
	}
	return code, fmt.Errorf(providerErrorFormat, value)
}

func logRedirect(ctx context.Context, event, code string, cause error) {
	level, known := redirectLevels[code]
	if !known {
		level = slog.LevelWarn
	}
	attrs := []any{keyReason, code}
	if cause != nil {
		attrs = append(attrs, logx.KeyError, cause)
	}
	slog.Log(ctx, level, event, attrs...)
}
