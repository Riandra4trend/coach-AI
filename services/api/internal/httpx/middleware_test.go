package httpx

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/messages"
)

const probePath = "/healthz"

func testRouter(handler http.HandlerFunc) http.Handler {
	router := chi.NewRouter()
	router.Use(RequestID, AccessLog(probePath), Recoverer)
	router.Get("/teams/{team}", handler)
	router.Get(probePath, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	return router
}

func TestRequestIDIsGeneratedOrKeptAndReturned(t *testing.T) {
	captureLogs(t)
	var seen string
	router := testRouter(func(w http.ResponseWriter, r *http.Request) { seen = logx.RequestID(r.Context()) })
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/teams/1", nil))
	if seen == "" || recorder.Header().Get(HeaderRequestID) != seen {
		t.Fatalf("a generated id reaches the handler and the response: %q %q", seen, recorder.Header().Get(HeaderRequestID))
	}
	for inbound, kept := range map[string]bool{"edge-req-1234": true, "bad\nid-1234567": false, "short": false} {
		request := httptest.NewRequest(http.MethodGet, "/teams/1", nil)
		request.Header.Set(HeaderRequestID, inbound)
		recorder = httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if (recorder.Header().Get(HeaderRequestID) == inbound) != kept {
			t.Errorf("inbound id %q kept=%v, answered %q", inbound, kept, recorder.Header().Get(HeaderRequestID))
		}
	}
}

func TestAccessLogRecordsRouteStatusAndDuration(t *testing.T) {
	logs := captureLogs(t)
	router := testRouter(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/teams/7", nil))
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, probePath, nil))
	var lines []map[string]any
	for _, raw := range strings.Split(strings.TrimSpace(logs.String()), "\n") {
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Fatalf("not JSON: %q", raw)
		}
		lines = append(lines, line)
	}
	if len(lines) != 2 {
		t.Fatalf("one line per request, got %d", len(lines))
	}
	request := lines[0]
	if request["msg"] != eventRequest || request[keyRoute] != "/teams/{team}" || request[keyStatus] != float64(http.StatusAccepted) ||
		request[logx.KeyRequestID] != recorder.Header().Get(HeaderRequestID) || request["level"] != "INFO" {
		t.Fatalf("unexpected access line %v", request)
	}
	if _, timed := request[keyDurationMS]; !timed {
		t.Fatalf("the line carries the duration: %v", request)
	}
	if lines[1]["level"] != "DEBUG" {
		t.Fatalf("a probe is logged at debug: %v", lines[1])
	}
}

func TestAccessLogKeepsTheStreamFlushable(t *testing.T) {
	captureLogs(t)
	flushable := false
	router := testRouter(func(w http.ResponseWriter, _ *http.Request) { _, flushable = w.(http.Flusher) })
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/teams/1", nil))
	if !flushable {
		t.Fatal("the chat stream needs http.Flusher through the access log")
	}
}

func TestRecovererAnswersTheEnvelopeAndLogsTheStack(t *testing.T) {
	logs := captureLogs(t)
	router := testRouter(func(http.ResponseWriter, *http.Request) { panic("nil map in handler") })
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/teams/1", nil))
	var envelope Envelope
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil || recorder.Code != http.StatusInternalServerError {
		t.Fatalf("a panic is a 500 envelope: %d %q", recorder.Code, recorder.Body.String())
	}
	if envelope.Error != messages.Internal || envelope.RequestID != recorder.Header().Get(HeaderRequestID) ||
		strings.Contains(recorder.Body.String(), "nil map") {
		t.Fatalf("the client sees no panic text: %+v", envelope)
	}
	if !strings.Contains(logs.String(), eventPanic) || !strings.Contains(logs.String(), "nil map in handler") ||
		!strings.Contains(logs.String(), `"status":500`) {
		t.Fatalf("the panic and the 500 are both logged: %s", logs.String())
	}
}

func TestRecovererLeavesAStartedResponseAlone(t *testing.T) {
	captureLogs(t)
	router := testRouter(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("event: text\n\n"))
		panic("after the stream started")
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/teams/1", nil))
	if recorder.Code != http.StatusOK || strings.Contains(recorder.Body.String(), messages.Internal) {
		t.Fatalf("nothing is appended to a response already sent: %q", recorder.Body.String())
	}
}

func TestThePrivateAPIAsksNotToBeIndexed(t *testing.T) {
	router := chi.NewRouter()
	router.Use(NoIndex)
	router.Get(PathRobots, Robots)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, PathRobots, nil))
	if recorder.Header().Get(HeaderRobotsTag) != robotsNoIndex || !strings.Contains(recorder.Body.String(), "Disallow: /") {
		t.Fatalf("robots: %q %q", recorder.Header().Get(HeaderRobotsTag), recorder.Body.String())
	}
}

func TestRecovererRepanicsAnAbortedHandler(t *testing.T) {
	captureLogs(t)
	defer func() {
		if recover() != http.ErrAbortHandler {
			t.Fatal("http.ErrAbortHandler must reach net/http")
		}
	}()
	Recoverer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })).
		ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}
