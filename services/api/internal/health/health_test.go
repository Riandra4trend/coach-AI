package health

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/football-coach-ai/api/internal/version"
)

func serve(t *testing.T, database Pinger, path string, into any) int {
	t.Helper()
	router := chi.NewRouter()
	Mount(router, database)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	if err := json.Unmarshal(recorder.Body.Bytes(), into); err != nil {
		t.Fatalf("%s answered %q", path, recorder.Body.String())
	}
	return recorder.Code
}

func TestLivenessNamesTheBuildWithoutTouchingTheDatabase(t *testing.T) {
	var body Liveness
	status := serve(t, func(context.Context) error { t.Fatal("liveness must not ping the database"); return nil }, PathLive, &body)
	if status != http.StatusOK || body.Status != StatusOK || body.Version != version.Version {
		t.Fatalf("liveness: %d %+v", status, body)
	}
}

func TestReadinessReportsTheDatabase(t *testing.T) {
	var body Readiness
	status := serve(t, func(context.Context) error { return nil }, PathReady, &body)
	if status != http.StatusOK || body.Status != StatusReady || body.Version != version.Version ||
		len(body.Dependencies) != 1 || body.Dependencies[0] != (Dependency{Name: DependencyDatabase, Status: DependencyUp}) {
		t.Fatalf("ready: %d %+v", status, body)
	}
	body = Readiness{}
	status = serve(t, func(context.Context) error { return errors.New("dial tcp 10.0.0.4:5432: connection refused") }, PathReady, &body)
	if status != http.StatusServiceUnavailable || body.Status != StatusNotReady || body.Dependencies[0].Status != DependencyDown {
		t.Fatalf("not ready: %d %+v", status, body)
	}
}
