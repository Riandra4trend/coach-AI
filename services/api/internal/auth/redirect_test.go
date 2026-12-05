package auth

import (
	"bytes"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/football-coach-ai/api/internal/logx"
)

func TestFailRedirectSendsACodeAndLogsTheCause(t *testing.T) {
	previous := slog.Default()
	defer slog.SetDefault(previous)
	var logs bytes.Buffer
	logx.Setup(logx.Options{Service: "api", Env: logx.EnvProduction, Version: "test", Writer: &logs})

	request := httptest.NewRequest(http.MethodGet, "/auth/google/callback?code=c&state=s", nil)
	request = request.WithContext(logx.WithRequestID(request.Context(), "req-redirect-1"))
	recorder := httptest.NewRecorder()
	FailRedirect(recorder, request, "https://coach.example.com/", QueryAuthError, "auth.sign_in_failed", RedirectServerError,
		errors.New("ERROR: relation \"sessions\" does not exist"))

	location, err := url.Parse(recorder.Header().Get("Location"))
	if err != nil || recorder.Code != http.StatusSeeOther {
		t.Fatalf("expected a 303, got %d %q", recorder.Code, recorder.Header().Get("Location"))
	}
	if location.Query().Get(QueryAuthError) != RedirectServerError || location.Query().Get(QueryRequestID) != "req-redirect-1" {
		t.Fatalf("the redirect carries the code and the request id only: %s", location)
	}
	if strings.Contains(location.String(), "relation") {
		t.Fatalf("the cause must not reach the browser: %s", location)
	}
	if !strings.Contains(logs.String(), `"reason":"server_error"`) || !strings.Contains(logs.String(), "relation") ||
		!strings.Contains(logs.String(), "req-redirect-1") || !strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Fatalf("the cause is logged with the request id: %s", logs.String())
	}
}

func TestProviderFailureNeverEchoesTheProviderText(t *testing.T) {
	if code, cause := ProviderFailure("access_denied"); code != RedirectCancelled || cause == nil {
		t.Fatalf("a refused consent is cancelled, got %s", code)
	}
	code, cause := ProviderFailure("<script>" + strings.Repeat("x", 200))
	if code != RedirectProviderError || len(cause.Error()) > 120 {
		t.Fatalf("any other value is provider_error, and the logged value is clipped: %s %d", code, len(cause.Error()))
	}
}
