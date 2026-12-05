package apperr

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/football-coach-ai/api/internal/messages"
)

func TestFromStatusKeepsTheStatusAndNamesTheKind(t *testing.T) {
	cases := []struct {
		status int
		kind   Kind
	}{
		{http.StatusBadRequest, KindValidation},
		{http.StatusUnprocessableEntity, KindValidation},
		{http.StatusForbidden, KindForbidden},
		{http.StatusNotFound, KindNotFound},
		{http.StatusConflict, KindConflict},
		{http.StatusUnsupportedMediaType, KindUnsupported},
		{http.StatusTooManyRequests, KindRateLimited},
		{http.StatusBadGateway, KindUpstream},
		{http.StatusServiceUnavailable, KindUnavailable},
		{http.StatusTeapot, KindValidation},
		{http.StatusInsufficientStorage, KindInternal},
	}
	for _, c := range cases {
		failure := FromStatus(c.status, "message")
		if failure.Status() != c.status || failure.Kind != c.kind || failure.Code != string(c.kind) {
			t.Errorf("%d: got %d %s %s", c.status, failure.Status(), failure.Kind, failure.Code)
		}
	}
}

func TestFromMapsDatabaseErrorsWithoutTheirText(t *testing.T) {
	cases := []struct {
		err     error
		status  int
		message string
	}{
		{pgx.ErrNoRows, http.StatusNotFound, messages.NotFound},
		{&pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"}, http.StatusConflict, messages.Duplicate},
		{&pgconn.PgError{Code: "23505", TableName: "calendar_events"}, http.StatusConflict, messages.CalendarDuplicate},
		{&pgconn.PgError{Code: "23P01", TableName: "calendar_events"}, http.StatusConflict, messages.CalendarOverlap},
		{&pgconn.PgError{Code: "23P01", TableName: "curricula"}, http.StatusConflict, messages.CurriculumOverlap},
		{&pgconn.PgError{Code: "23P01", TableName: "matches"}, http.StatusConflict, messages.Overlap},
		{&pgconn.PgError{Code: "23503"}, http.StatusBadRequest, messages.ReferenceUnavailable},
		{&pgconn.PgError{Code: "22003"}, http.StatusBadRequest, messages.ValueOutOfRange},
		{&pgconn.PgError{Code: "22P02", Message: `invalid input syntax for type uuid: "x"`}, http.StatusBadRequest, messages.ValueOutOfRange},
		{&pgconn.PgError{Code: "40P01"}, http.StatusConflict, messages.ChangedWhileSaving},
		{&pgconn.PgError{Code: "57P03"}, http.StatusServiceUnavailable, messages.Unavailable},
		{&pgconn.PgError{Code: "42P01", Message: `relation "secret_table" does not exist`}, http.StatusInternalServerError, messages.Internal},
		{context.DeadlineExceeded, http.StatusGatewayTimeout, messages.Timeout},
		{context.Canceled, StatusClientClosed, messages.Canceled},
		{errors.New("dial tcp 10.0.0.4:5432: connect: connection refused"), http.StatusInternalServerError, messages.Internal},
	}
	for _, c := range cases {
		failure := From(fmt.Errorf("loading the team: %w", c.err))
		if failure.Status() != c.status || failure.Message != c.message {
			t.Errorf("%v: got %d %q", c.err, failure.Status(), failure.Message)
		}
		if !errors.Is(failure, c.err) {
			t.Errorf("%v: the cause must stay reachable for the log", c.err)
		}
		if strings.Contains(failure.Message, "10.0.0.4") || strings.Contains(failure.Message, "secret_table") {
			t.Errorf("%v leaked into %q", c.err, failure.Message)
		}
	}
	if From(nil) != nil {
		t.Fatal("no error maps to no failure")
	}
}

func TestTypedErrorsKeepTheirIdentityThroughWrapping(t *testing.T) {
	sentinel := Coded(KindRateLimited, "budget", "Budget spent.")
	wrapped := fmt.Errorf("round 2: %w", sentinel)
	if From(wrapped) != sentinel || !errors.Is(wrapped, sentinel) || KindOf(wrapped) != KindRateLimited {
		t.Fatal("a typed error found in the chain is used as it is")
	}
	if MessageOf(errors.New("raw"), "fallback") != "fallback" || MessageOf(wrapped, "fallback") != "Budget spent." {
		t.Fatal("MessageOf returns the typed message or the fallback")
	}
	if KindOf(errors.New("raw")) != "" {
		t.Fatal("an untyped error has no kind")
	}
}

func TestErrorTextAndStatusOverride(t *testing.T) {
	cause := errors.New("pq: connection reset")
	failure := Wrap(KindUpstream, "The assistant could not answer.", cause)
	if failure.Error() != "The assistant could not answer.: pq: connection reset" || errors.Unwrap(failure) != cause {
		t.Fatalf("the error text keeps the cause for logs: %q", failure.Error())
	}
	invalid := Invalid("team_id", "Choose a team.")
	unprocessable := invalid.WithStatus(http.StatusUnprocessableEntity)
	if invalid.Status() != http.StatusBadRequest || unprocessable.Status() != http.StatusUnprocessableEntity || unprocessable.Field != "team_id" {
		t.Fatal("WithStatus returns a copy and leaves the original alone")
	}
	if New(KindTimeout, "slow").Status() != http.StatusGatewayTimeout || (&Error{Kind: "unknown"}).Status() != http.StatusInternalServerError {
		t.Fatal("kinds have default statuses and an unknown kind is a 500")
	}
	if WrapCoded(KindUpstream, "ai_failed", "m", cause).Code != "ai_failed" {
		t.Fatal("a coded wrap keeps its code")
	}
}
