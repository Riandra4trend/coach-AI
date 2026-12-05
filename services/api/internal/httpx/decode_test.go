package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/football-coach-ai/api/internal/messages"
)

type decodeTarget struct {
	TeamID  string `json:"team_id"`
	Minutes int    `json:"minutes"`
	Tags    []int  `json:"tags"`
}

func decodeBody(t *testing.T, body string) (*httptest.ResponseRecorder, Envelope, bool) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/teams", strings.NewReader(body))
	recorder := httptest.NewRecorder()
	var target decodeTarget
	ok := Decode(recorder, request, &target)
	var envelope Envelope
	if !ok {
		if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("a rejected body is answered with the envelope: %q", recorder.Body.String())
		}
	}
	return recorder, envelope, ok
}

func TestDecodeDescribesBadBodiesWithoutDecoderInternals(t *testing.T) {
	captureLogs(t)
	cases := []struct {
		body, code, field, message string
	}{
		{"", CodeInvalidJSON, "", messages.BodyEmpty},
		{`{"team_id":`, CodeInvalidJSON, "", messages.BodyIncomplete},
		{`{"team_id" "x"}`, CodeInvalidJSON, "", messages.BodyNotJSON},
		{`[1,2]`, CodeInvalidJSON, "", messages.BodyWrongShape},
		{`{"colour":"red"}`, CodeInvalidField, "colour", `The request has an unknown field "colour".`},
		{`{"minutes":"ninety"}`, CodeInvalidField, "minutes", `The field "minutes" must be a number.`},
		{`{"tags":"x"}`, CodeInvalidField, "tags", `The field "tags" must be a list.`},
		{`{"team_id":"a"} {"team_id":"b"}`, CodeInvalidJSON, "", messages.BodyMultipleValues},
	}
	for _, c := range cases {
		recorder, envelope, ok := decodeBody(t, c.body)
		if ok || recorder.Code != http.StatusBadRequest || envelope.Code != c.code || envelope.Field != c.field || envelope.Error != c.message {
			t.Errorf("%q: got %d %+v", c.body, recorder.Code, envelope)
		}
		for _, internal := range []string{"json:", "Go struct", "decodeTarget", "invalid character"} {
			if strings.Contains(envelope.Error, internal) {
				t.Errorf("%q leaked %q in %q", c.body, internal, envelope.Error)
			}
		}
	}
	if _, _, ok := decodeBody(t, `{"team_id":"a","minutes":90}`); !ok {
		t.Fatal("a valid body decodes")
	}
}

func TestDecodeRefusesAnOversizedBody(t *testing.T) {
	captureLogs(t)
	recorder, envelope, ok := decodeBody(t, `{"team_id":"`+strings.Repeat("x", 1<<20)+`"}`)
	if ok || recorder.Code != http.StatusRequestEntityTooLarge || envelope.Code != CodeBodyTooLarge {
		t.Fatalf("oversized: %d %+v", recorder.Code, envelope)
	}
}

func TestUnknownFieldNamesAreClipped(t *testing.T) {
	failure := DecodeError(unknownFieldError(strings.Repeat("f", 300)))
	if len([]rune(failure.Field)) != maxFieldLength {
		t.Fatalf("an attacker-sized field name is clipped, got %d runes", len([]rune(failure.Field)))
	}
}

type unknownFieldError string

func (e unknownFieldError) Error() string { return unknownFieldPrefix + `"` + string(e) + `"` }
