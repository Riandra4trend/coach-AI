package curriculum

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/calendar"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/store"
	"github.com/football-coach-ai/api/internal/training"
)

// These tests run the handlers against a real PostgreSQL with row-level security, as the
// application role. Point TEST_DATABASE_URL at the coach_app role on a migrated test database.

var jakarta = func() *time.Location {
	location, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		panic(err)
	}
	return location
}()

// fixedNow is Thursday 1 October 2026, 09:00 in Jakarta: before every curriculum in these tests.
var fixedNow = time.Date(2026, 10, 1, 9, 0, 0, 0, jakarta)

type testbed struct {
	db        *store.Store
	org       string
	team      string
	otherTeam string
	facility  string
	users     map[string]string
}

func (f *testbed) principal(role string) auth.Principal {
	actual := role
	if role == "OUTSIDER" {
		actual = "HEAD_COACH"
	}
	return auth.Principal{UserID: f.users[role], OrganizationID: f.org, Role: actual}
}

func (f *testbed) exec(t *testing.T, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	ctx := auth.WithPrincipal(context.Background(), f.principal("OWNER"))
	if err := f.db.WithIdentity(ctx, f.org, f.users["OWNER"], func(tx pgx.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatalf("fixture: %v", err)
	}
}

func openStore(t *testing.T) *store.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to the coach_app role on a migrated test database to run the curriculum integration tests")
	}
	db, err := store.New(context.Background(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(db.Pool.Close)
	return db
}

// newFixture creates an organization with a U12 team (Tuesday/Thursday, 75 minutes), a second
// team, staff in several roles, a squad, a facility and equipment.
func newFixture(t *testing.T, db *store.Store) *testbed {
	t.Helper()
	f := &testbed{db: db, org: store.NewID(), team: store.NewID(), otherTeam: store.NewID(), facility: store.NewID(), users: map[string]string{}}
	roles := []string{"OWNER", "HEAD_COACH", "ASSISTANT_COACH", "ANALYST", "OUTSIDER", "PLAYER"}
	for _, role := range roles {
		f.users[role] = store.NewID()
	}
	ctx := context.Background()
	if err := db.WithIdentity(ctx, "", "", func(tx pgx.Tx) error {
		for role, id := range f.users {
			if _, err := tx.Exec(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,$3)`, id, strings.ToLower(role)+"@example.test", role); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("users: %v", err)
	}
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO organizations(id,name,timezone) VALUES($1,'Test Academy','Asia/Jakarta')`, f.org); err != nil {
			return err
		}
		for _, role := range roles {
			actual := role
			if role == "OUTSIDER" {
				actual = "HEAD_COACH"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,$3)`, f.org, f.users[role], actual); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO teams(id,organization_id,name,age_group,level,formation,philosophy,training_days,duration_minutes)
		 VALUES($1,$2,'Lions U12','U12','Academy','4-3-3','Brave possession from the goalkeeper','{TUESDAY,THURSDAY}',75),
		       ($3,$2,'Tigers U14','U14','Academy','','','{MONDAY,WEDNESDAY}',90)`, f.team, f.org, f.otherTeam); err != nil {
			return err
		}
		for _, role := range []string{"HEAD_COACH", "ASSISTANT_COACH", "ANALYST", "PLAYER"} {
			if role == "PLAYER" {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3)`, f.org, f.users[role], f.team); err != nil {
				return err
			}
		}
		for index := 0; index < 15; index++ {
			status := "AVAILABLE"
			if index == 14 {
				status = "INJURED"
			}
			if _, err := tx.Exec(ctx, `INSERT INTO players(id,organization_id,team_id,first_name,status) VALUES($1,$2,$3,$4,$5)`,
				store.NewID(), f.org, f.team, fmt.Sprintf("Player %d", index+1), status); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO facilities(id,organization_id,name) VALUES($1,$2,'Main pitch')`, f.facility, f.org); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO equipment_inventory(id,organization_id,name,quantity) VALUES
		 (gen_random_uuid(),$1,'cones',40),(gen_random_uuid(),$1,'bibs',10),(gen_random_uuid(),$1,'balls',20)`, f.org)
		return err
	})
	return f
}

func samplePlan(title, load string, duration, players int) map[string]any {
	first := duration / 3
	return map[string]any{
		"title": title, "primary_objective": "Objective for " + title, "duration_minutes": duration, "training_load": load,
		"player_count": players, "why_this_session": "Delivers the curriculum block.",
		"activities": []map[string]any{
			{"title": "Activation", "duration_minutes": first, "objective": "Warm up with the ball", "setup": "20x20m grid",
				"rules": []string{"Two touch"}, "coaching_points": []string{"Scan first"}, "progressions": []string{"One touch"},
				"regressions": []string{"Free touches"}, "equipment": []map[string]any{{"name": "cones", "quantity": 8}}},
			{"title": "Game", "duration_minutes": duration - first, "objective": "Apply it", "setup": "7v7 on half a pitch",
				"rules": []string{"Score after five passes"}, "coaching_points": []string{"Support angles"}, "progressions": []string{"Fewer touches"},
				"regressions": []string{"Extra neutral"}, "equipment": []map[string]any{{"name": "bibs", "quantity": 14}}},
		},
		"equipment":       []map[string]any{{"name": "cones", "quantity": 8}, {"name": "bibs", "quantity": 14}},
		"success_metrics": []string{"More forward passes"}, "source_ids": []string{},
	}
}

func (f *testbed) training(t *testing.T, team, title, load, status string) string {
	t.Helper()
	raw, err := json.Marshal(samplePlan(title, load, 75, 14))
	if err != nil {
		t.Fatal(err)
	}
	var id string
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		session, err := training.Insert(ctx, tx, f.org, team, f.users["OWNER"], "COACH_CREATED", raw)
		if err != nil {
			return err
		}
		id = session.ID
		if status != "DRAFT" {
			_, err = tx.Exec(ctx, `UPDATE training_sessions SET status=$3 WHERE organization_id=$1 AND id=$2`, f.org, id, status)
		}
		return err
	})
	return id
}

func (f *testbed) knowledge(t *testing.T, text string) string {
	t.Helper()
	document, chunk := store.NewID(), store.NewID()
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO knowledge_documents(id,organization_id,title,filename,content_type,object_key,status,chunk_count,active_version,index_version,created_by)
		 VALUES($1,$2,'Academy passing curriculum','passing.pdf','application/pdf',$4,'PROCESSED',1,1,'v1',$3)`, document, f.org, f.users["OWNER"], "test/"+document); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO document_chunks(id,organization_id,document_id,version,chunk_index,title,section,page,chunk_text,embedding_model,embedding_dimensions,index_version)
		 VALUES($1,$2,$3,1,0,'Academy passing curriculum','Build-up',3,$4,'test-embed',768,'v1')`, chunk, f.org, document, text)
		return err
	})
	return chunk
}

func (f *testbed) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error { return tx.QueryRow(ctx, query, args...).Scan(&n) })
	return n
}

// fakeGemini is a contract double for the Gemini generateContent endpoint. It answers with the
// queued replies in order (repeating the last) and records every prompt it was sent.
type fakeGemini struct {
	server  *httptest.Server
	mu      sync.Mutex
	replies []string
	prompts []string
	systems []string
}

func newFakeGemini(t *testing.T, replies ...string) *fakeGemini {
	fake := &fakeGemini{replies: replies}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, ":generateContent") {
			http.Error(w, "unexpected path "+r.URL.Path, 404)
			return
		}
		var body struct {
			Contents []struct {
				Parts []struct{ Text string } `json:"parts"`
			} `json:"contents"`
			SystemInstruction struct {
				Parts []struct{ Text string } `json:"parts"`
			} `json:"systemInstruction"`
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil || len(body.Contents) == 0 {
			http.Error(w, "bad request", 400)
			return
		}
		fake.mu.Lock()
		fake.prompts = append(fake.prompts, body.Contents[0].Parts[0].Text)
		if len(body.SystemInstruction.Parts) > 0 {
			fake.systems = append(fake.systems, body.SystemInstruction.Parts[0].Text)
		}
		reply := fake.replies[min(len(fake.prompts), len(fake.replies))-1]
		fake.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": reply}}},
				"finishReason": "STOP",
			}},
			"usageMetadata": map[string]any{"promptTokenCount": 120, "candidatesTokenCount": 480, "totalTokenCount": 600},
			"modelVersion":  "test-model",
		})
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (g *fakeGemini) calls() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]string(nil), g.prompts...)
}

func newService(t *testing.T, f *testbed, gemini *fakeGemini, budget int) *Service {
	t.Helper()
	cfg := config.Config{Env: "test", IndexVersion: "v1", GeminiModel: "test-model", GeminiEmbeddingModel: "test-embed",
		EmbeddingDimensions: 768, AIRequestsPerDay: budget}
	if gemini != nil {
		cfg.GeminiAPIKey, cfg.GeminiBaseURL = "test-key", gemini.server.URL
	}
	assistant, err := ai.New(context.Background(), cfg, f.db)
	if err != nil {
		t.Fatalf("ai service: %v", err)
	}
	events, err := calendar.New(cfg, f.db)
	if err != nil {
		t.Fatalf("calendar service: %v", err)
	}
	svc := New(cfg, f.db, events, assistant.Assistant())
	svc.now = func() time.Time { return fixedNow }
	return svc
}

type client struct {
	t       *testing.T
	handler http.Handler
	prefix  string
}

// as mounts the module (and the calendar, whose shared creation path it uses) behind a
// principal injected where the session middleware would put it.
func (f *testbed) as(t *testing.T, svc *Service, role string) client {
	p := f.principal(role)
	router := chi.NewRouter()
	router.Route("/api/v1/organizations/{org}", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), p)))
			})
		})
		svc.Routes(r)
		svc.calendar.Routes(r)
	})
	return client{t: t, handler: router, prefix: "/api/v1/organizations/" + p.OrganizationID}
}

func (c client) do(method, path string, body any, want int, out any) []byte {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, c.prefix+path, reader)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	c.handler.ServeHTTP(recorder, request)
	if recorder.Code != want {
		c.t.Fatalf("%s %s: status %d, want %d: %s", method, path, recorder.Code, want, recorder.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(recorder.Body.Bytes(), out); err != nil {
			c.t.Fatalf("decode %s: %v: %s", path, err, recorder.Body.String())
		}
	}
	return recorder.Body.Bytes()
}

func errorText(raw []byte) string {
	var body struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(raw, &body)
	return body.Error
}

func expectError(t *testing.T, raw []byte, fragment string) {
	t.Helper()
	if message := errorText(raw); !strings.Contains(message, fragment) {
		t.Fatalf("expected an error containing %q, got %q", fragment, message)
	}
}

func threeWeeks(team string) map[string]any {
	return map[string]any{
		"team_id": team, "title": "Autumn passing block", "description": "Receiving, passing, playing forward.",
		"start_date": "2026-10-05", "end_date": "2026-10-25",
		"development_objectives": []string{"Receive on the back foot", "Play forward when possible"},
		"blocks": []map[string]any{
			{"title": "Receiving", "start_date": "2026-10-05", "end_date": "2026-10-11", "technical_focus": "First touch",
				"session_outlines":   []map[string]any{{"title": "Half-turn receiving", "objective": "Open body", "training_load": "MEDIUM"}, {"title": "Rondos", "objective": "Angles", "training_load": "LOW"}},
				"success_indicators": []string{"Receives facing forward"}},
			{"title": "Passing", "start_date": "2026-10-12", "end_date": "2026-10-18",
				"session_outlines": []map[string]any{{"title": "Passing lanes", "objective": "Split lines", "training_load": "HIGH"}}},
			{"title": "Playing forward", "start_date": "2026-10-19", "end_date": "2026-10-25",
				"session_outlines": []map[string]any{{"title": "Third-man runs", "objective": "Combine", "training_load": "LOW"}}},
		},
	}
}

func asInputs(blocks []Block) []map[string]any {
	items := make([]map[string]any, 0, len(blocks))
	for _, block := range blocks {
		items = append(items, map[string]any{
			"id": block.ID, "title": block.Title, "start_date": block.StartDate, "end_date": block.EndDate,
			"technical_focus": block.TechnicalFocus, "session_outlines": block.SessionOutlines, "success_indicators": block.SuccessIndicators,
		})
	}
	return items
}

func TestIntegrationCurriculumLifecycle(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head, assistant := f.as(t, svc, "HEAD_COACH"), f.as(t, svc, "ASSISTANT_COACH")

	invalid := threeWeeks(f.team)
	invalid["end_date"] = "2026-10-20"
	expectError(t, assistant.do("POST", "/curricula", invalid, 400, nil), "outside the curriculum's dates")

	var created Detail
	assistant.do("POST", "/curricula", threeWeeks(f.team), 201, &created)
	if created.Status != "DRAFT" || created.Origin != "COACH_CREATED" || created.Version != 1 || created.SessionsPerWeek != 2 ||
		len(created.Blocks) != 3 || created.Blocks[1].Sequence != 2 || created.CreatedBy == nil {
		t.Fatalf("unexpected created curriculum: %+v", created.Curriculum)
	}
	if len(created.Blocks[0].SessionOutlines) != 2 || created.Blocks[0].SessionOutlines[0].TrainingLoad != "MEDIUM" || created.Citations == nil {
		t.Fatalf("blocks and citations not returned: %+v", created.Blocks[0])
	}

	var list struct{ Items []Curriculum }
	head.do("GET", "/curricula?team_id="+f.team, nil, 200, &list)
	if len(list.Items) != 1 || list.Items[0].BlockCount != 3 {
		t.Fatalf("list should show one curriculum with three blocks: %+v", list.Items)
	}
	head.do("GET", "/curricula?team_id="+f.team+"&status=BOGUS", nil, 400, nil)

	path := "/curricula/" + created.ID
	expectError(t, assistant.do("PATCH", path, map[string]any{"version": 7, "title": "x"}, 409, nil), "Reload")

	blocks := asInputs(created.Blocks)
	blocks = append(blocks, map[string]any{"title": "Assessment week", "start_date": "2026-10-26", "end_date": "2026-11-01"})
	var edited Detail
	assistant.do("PATCH", path, map[string]any{"version": 1, "title": "Autumn passing", "end_date": "2026-11-01", "blocks": blocks}, 200, &edited)
	if edited.Version != 2 || edited.Title != "Autumn passing" || len(edited.Blocks) != 4 || edited.Blocks[0].ID != created.Blocks[0].ID {
		t.Fatalf("draft edit not applied: %+v", edited.Curriculum)
	}

	assistant.do("POST", path+"/approve", map[string]any{"version": 2}, 403, nil)
	expectError(t, head.do("POST", path+"/approve", map[string]any{"version": 1}, 409, nil), "changed")
	var approved Detail
	head.do("POST", path+"/approve", map[string]any{"version": 2}, 200, &approved)
	if approved.Status != "ACTIVE" || approved.ApprovedVersion == nil || *approved.ApprovedVersion != 2 || approved.Version != 3 ||
		approved.ApprovedBy == nil || *approved.ApprovedBy != f.users["HEAD_COACH"] {
		t.Fatalf("approval not recorded: %+v", approved.Curriculum)
	}
	expectError(t, head.do("POST", path+"/approve", map[string]any{"version": 3}, 409, nil), "Only draft")

	// Active: text edits with training:write, structure needs training:approve.
	text := asInputs(approved.Blocks)
	text[0]["title"] = "Receiving under pressure"
	var active Detail
	assistant.do("PATCH", path, map[string]any{"version": 3, "description": "Updated", "blocks": text}, 200, &active)
	if active.Status != "ACTIVE" || active.Version != 4 || active.Blocks[0].Title != "Receiving under pressure" {
		t.Fatalf("text edit on an active curriculum failed: %+v", active.Curriculum)
	}
	expectError(t, assistant.do("PATCH", path, map[string]any{"version": 4, "end_date": "2026-11-08"}, 403, nil), "training:approve")

	// A second plan over the same dates cannot become active too.
	var second Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &second)
	expectError(t, head.do("POST", "/curricula/"+second.ID+"/approve", map[string]any{"version": 1}, 409, nil), "already active")

	var completed Detail
	head.do("POST", path+"/complete", map[string]any{"version": 4}, 200, &completed)
	if completed.Status != "COMPLETED" {
		t.Fatalf("expected COMPLETED, got %s", completed.Status)
	}
	expectError(t, head.do("PATCH", path, map[string]any{"version": 5, "title": "x"}, 409, nil), "history")
	head.do("POST", path+"/archive", map[string]any{"version": 5}, 400, nil)
	expectError(t, assistant.do("POST", path+"/archive", map[string]any{"version": 5, "confirmed": true}, 403, nil), "training:approve")
	var archived Detail
	head.do("POST", path+"/archive", map[string]any{"version": 5, "confirmed": true}, 200, &archived)
	if archived.Status != "ARCHIVED" || archived.Version != 6 {
		t.Fatalf("expected ARCHIVED v6, got %s v%d", archived.Status, archived.Version)
	}
	// With the first plan archived the second can now be approved.
	head.do("POST", "/curricula/"+second.ID+"/approve", map[string]any{"version": 1}, 200, nil)

	kinds := f.count(t, `SELECT count(DISTINCT action) FROM audit_logs WHERE organization_id=$1 AND resource_id=$2`, f.org, created.ID)
	rows := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND resource_id=$2`, f.org, created.ID)
	if kinds != 5 || rows != 6 {
		t.Fatalf("expected created, updated (twice), approved, completed and archived audits, got %d kinds in %d rows", kinds, rows)
	}
}

func TestIntegrationTenantIsolation(t *testing.T) {
	db := openStore(t)
	f := newFixture(t, db)
	other := newFixture(t, db)
	svc := newService(t, f, nil, 100)
	otherSvc := newService(t, other, nil, 100)
	var created Detail
	f.as(t, svc, "HEAD_COACH").do("POST", "/curricula", threeWeeks(f.team), 201, &created)
	path := "/curricula/" + created.ID

	// Another organization's owner cannot see or touch it, even by identifier.
	foreign := other.as(t, otherSvc, "OWNER")
	foreign.do("GET", path, nil, 404, nil)
	foreign.do("PATCH", path, map[string]any{"version": 1, "title": "Taken"}, 404, nil)
	foreign.do("POST", path+"/schedule/preview", map[string]any{"start_time": "17:30"}, 404, nil)
	foreign.do("POST", "/curricula", threeWeeks(f.team), 403, nil)

	// A head coach of the same academy who is not assigned to the team is refused.
	outsider := f.as(t, svc, "OUTSIDER")
	expectError(t, outsider.do("GET", path, nil, 403, nil), "access to this team")
	outsider.do("GET", "/curricula?team_id="+f.team, nil, 403, nil)
	outsider.do("POST", path+"/schedule/preview", map[string]any{"start_time": "17:30"}, 403, nil)

	// Roles without the permission are refused before any data is read.
	f.as(t, svc, "PLAYER").do("GET", path, nil, 403, nil)
	f.as(t, svc, "ANALYST").do("POST", "/curricula", threeWeeks(f.team), 403, nil)
	f.as(t, svc, "ANALYST").do("GET", path, nil, 200, nil)
	f.as(t, svc, "ASSISTANT_COACH").do("POST", path+"/schedule/preview", map[string]any{"start_time": "17:30"}, 403, nil)

	if n := f.count(t, `SELECT count(*) FROM curricula WHERE organization_id=$1 AND title='Taken'`, f.org); n != 0 {
		t.Fatal("a foreign write must not land")
	}
}

func TestIntegrationLinkPreviewAndConfirm(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head, assistant := f.as(t, svc, "HEAD_COACH"), f.as(t, svc, "ASSISTANT_COACH")

	var c Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &c)
	path := "/curricula/" + c.ID
	t1 := f.training(t, f.team, "Half-turn receiving", "MEDIUM", "APPROVED")
	t2 := f.training(t, f.team, "Passing lanes", "HIGH", "APPROVED")
	t3 := f.training(t, f.team, "Third-man runs", "LOW", "APPROVED")
	t4 := f.training(t, f.team, "Rondos", "LOW", "DRAFT")
	foreignTeam := f.training(t, f.otherTeam, "U14 session", "LOW", "APPROVED")

	link := func(block int, training string, outline any, want int) []byte {
		return assistant.do("POST", fmt.Sprintf("%s/blocks/%s/sessions", path, c.Blocks[block].ID),
			map[string]any{"training_id": training, "outline_index": outline}, want, nil)
	}
	var linked LinkedSession
	assistant.do("POST", path+"/blocks/"+c.Blocks[0].ID+"/sessions", map[string]any{"training_id": t1, "outline_index": 0}, 201, &linked)
	if linked.ID != t1 || linked.BlockID != c.Blocks[0].ID || linked.OutlineIndex == nil || *linked.OutlineIndex != 0 || linked.Status != "APPROVED" ||
		linked.Version < 1 {
		t.Fatalf("unexpected link: %+v", linked)
	}
	link(0, t4, 1, 201)
	link(1, t2, 0, 201)
	link(2, t3, nil, 201)
	// Outline 0 of block 1 already holds t1; linking follows the same one-session rule as drafting.
	spare := f.training(t, f.team, "Spare session", "LOW", "APPROVED")
	expectError(t, link(0, spare, 0, 409), "already has a session")
	expectError(t, link(1, t1, nil, 409), "already part of")
	expectError(t, link(1, foreignTeam, nil, 400), "different team")
	expectError(t, link(1, store.NewID(), nil, 404), "not found")
	expectError(t, link(1, t4, 5, 400), "outline_index")

	// Commitments the preview must respect: a match the day after block 2's Tuesday, a
	// friendly on block 3's Tuesday, a video session on block 3's Thursday, and the U14s
	// holding the facility on block 2's Tuesday evening.
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO matches(id,organization_id,team_id,opponent,competition,starts_at)
		 VALUES(gen_random_uuid(),$1,$2,'Rivals FC','League',$3)`, f.org, f.team, time.Date(2026, 10, 14, 16, 0, 0, 0, jakarta)); err != nil {
			return err
		}
		insert := `INSERT INTO calendar_events(id,organization_id,team_id,facility_id,title,event_type,starts_at,ends_at,timezone,created_by)
		 VALUES(gen_random_uuid(),$1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,'Asia/Jakarta',$8)`
		for _, event := range []struct {
			team, facility, title, kind string
			start, end                  time.Time
		}{
			{f.team, "", "Friendly vs Academy B", "FRIENDLY", time.Date(2026, 10, 20, 10, 0, 0, 0, jakarta), time.Date(2026, 10, 20, 11, 30, 0, 0, jakarta)},
			{f.team, "", "Video review", "VIDEO_SESSION", time.Date(2026, 10, 22, 17, 0, 0, 0, jakarta), time.Date(2026, 10, 22, 18, 0, 0, 0, jakarta)},
			{f.otherTeam, f.facility, "U14 training", "TRAINING", time.Date(2026, 10, 13, 17, 0, 0, 0, jakarta), time.Date(2026, 10, 13, 19, 0, 0, 0, jakarta)},
		} {
			if _, err := tx.Exec(ctx, insert, f.org, event.team, event.facility, event.title, event.kind, event.start, event.end, f.users["OWNER"]); err != nil {
				return err
			}
		}
		return nil
	})

	previewBody := map[string]any{"start_time": "17:30", "skip_dates": []string{"2026-10-08"}, "location": "Pitch 1"}
	var draftPreview Preview
	head.do("POST", path+"/schedule/preview", previewBody, 200, &draftPreview)
	if draftPreview.CanConfirm || !strings.Contains(draftPreview.Notice, "Approve this curriculum") {
		t.Fatalf("a draft curriculum can be previewed but not confirmed: %+v", draftPreview)
	}
	expectError(t, head.do("POST", path+"/schedule", map[string]any{"version": 1, "slots": []map[string]any{
		{"training_id": t1, "starts_at": "2026-10-06T17:30:00+07:00", "ends_at": "2026-10-06T18:45:00+07:00"}}}, 409, nil), "Approve this curriculum")

	head.do("POST", path+"/approve", map[string]any{"version": 1}, 200, nil)
	var preview Preview
	head.do("POST", path+"/schedule/preview", previewBody, 200, &preview)
	if !preview.CanConfirm || preview.Version != 2 || preview.Timezone != "Asia/Jakarta" {
		t.Fatalf("unexpected preview header: %+v", preview)
	}
	slots := map[string]Slot{}
	for _, slot := range preview.Slots {
		slots[slot.TrainingID] = slot
	}
	if s := slots[t1]; s.Date != "2026-10-06" || s.Status != "READY" || s.StartsAt.Format(time.RFC3339) != "2026-10-06T17:30:00+07:00" || s.Location != "Pitch 1" {
		t.Fatalf("t1 should be Tuesday 6 Oct 17:30: %+v", s)
	}
	if s := slots[t2]; s.Date != "2026-10-13" || s.Status != "READY" || len(s.Warnings) != 1 || !strings.Contains(s.Warnings[0], "Rivals FC") {
		t.Fatalf("t2 should be Tuesday 13 Oct with a day-before-match warning: %+v", s)
	}
	if s := slots[t3]; s.Date != "2026-10-22" || s.Status != "CONFLICT" || len(s.Conflicts) != 1 || s.Conflicts[0].Title != "Video review" {
		t.Fatalf("t3 should move past the friendly to Thursday and clash with the video session: %+v", s)
	}
	if len(preview.Unplaced) != 1 || preview.Unplaced[0].TrainingID != t4 || preview.Unplaced[0].Reason != "NOT_APPROVED" {
		t.Fatalf("the draft session should be listed as needing approval: %+v", preview.Unplaced)
	}
	skipped := map[string]string{}
	for _, item := range preview.SkippedDays {
		skipped[item.Date] = item.Reason
	}
	if skipped["2026-10-08"] != "SKIP_DATE" || skipped["2026-10-20"] != "MATCH_DAY" {
		t.Fatalf("expected the holiday and the friendly as skipped days: %+v", preview.SkippedDays)
	}
	// Match days are listed whether or not they fall on a training day: the Wednesday match too.
	fixtures := map[string]string{}
	for _, day := range preview.MatchDays {
		fixtures[day.Date] = day.Detail
	}
	if len(preview.MatchDays) != 2 || !strings.Contains(fixtures["2026-10-14"], "Rivals FC") || !strings.Contains(fixtures["2026-10-20"], "Friendly vs Academy B") ||
		preview.MatchDays[0].Weekday != "WEDNESDAY" {
		t.Fatalf("expected the match and the friendly as match days: %+v", preview.MatchDays)
	}
	var withFacility Preview
	head.do("POST", path+"/schedule/preview", map[string]any{"start_time": "17:30", "facility_id": f.facility}, 200, &withFacility)
	for _, slot := range withFacility.Slots {
		if slot.TrainingID == t2 && (slot.Status != "CONFLICT" || slot.Conflicts[0].Kind != "FACILITY" || slot.Conflicts[0].Title != otherTeamLabel ||
			slot.Conflicts[0].EventID != "") {
			t.Fatalf("another team's facility booking is a nameless conflict: %+v", slot)
		}
	}
	head.do("POST", path+"/schedule/preview", map[string]any{"start_time": "5pm"}, 400, nil)
	head.do("POST", path+"/schedule/preview", map[string]any{"start_time": "17:30", "facility_id": store.NewID()}, 404, nil)

	slot := func(training, start, end string) map[string]any {
		return map[string]any{"training_id": training, "starts_at": start, "ends_at": end, "location": "Pitch 1"}
	}
	good1 := slot(t1, "2026-10-06T17:30:00+07:00", "2026-10-06T18:45:00+07:00")
	good2 := slot(t2, "2026-10-13T17:30:00+07:00", "2026-10-13T18:45:00+07:00")
	clash3 := slot(t3, "2026-10-22T17:30:00+07:00", "2026-10-22T18:45:00+07:00")
	good3 := slot(t3, "2026-10-22T18:15:00+07:00", "2026-10-22T19:30:00+07:00")
	confirm := func(want int, slots ...map[string]any) []byte {
		return head.do("POST", path+"/schedule", map[string]any{"version": 2, "slots": slots}, want, nil)
	}
	assistant.do("POST", path+"/schedule", map[string]any{"version": 2, "slots": []any{good1}}, 403, nil)
	expectError(t, head.do("POST", path+"/schedule", map[string]any{"version": 1, "slots": []any{good1}}, 409, nil), "Reload the preview")
	expectError(t, confirm(409, slot(t4, "2026-10-06T17:30:00+07:00", "2026-10-06T18:45:00+07:00")), "not approved")
	expectError(t, confirm(409, slot(t3, "2026-10-20T17:30:00+07:00", "2026-10-20T18:45:00+07:00")), "match day")
	expectError(t, confirm(409, slot(t3, "2026-10-13T19:30:00+07:00", "2026-10-13T20:45:00+07:00")), "inside the block")
	expectError(t, confirm(400, slot(foreignTeam, "2026-10-06T17:30:00+07:00", "2026-10-06T18:45:00+07:00")), "not a session of this curriculum")
	facilitySlot := slot(t2, "2026-10-13T17:30:00+07:00", "2026-10-13T18:45:00+07:00")
	facilitySlot["facility_id"] = f.facility
	expectError(t, confirm(409, good1, facilitySlot), "booked by another team")

	// All or nothing: the valid first slot is rolled back with the clashing one.
	expectError(t, confirm(409, good1, clash3), "Video review")
	if n := f.count(t, `SELECT count(*) FROM calendar_events WHERE organization_id=$1 AND training_id=$2`, f.org, t1); n != 0 {
		t.Fatalf("a failed confirmation must not leave events behind, found %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM training_sessions WHERE organization_id=$1 AND id=$2 AND status='APPROVED'`, f.org, t1); n != 1 {
		t.Fatal("a failed confirmation must not change session status")
	}

	var result struct {
		Items    []calendar.Event `json:"items"`
		Warnings []string         `json:"warnings"`
	}
	head.do("POST", path+"/schedule", map[string]any{"version": 2, "slots": []any{good1, good2, good3}}, 201, &result)
	if len(result.Items) != 3 || result.Items[0].EventType != "TRAINING" || result.Items[0].Timezone != "Asia/Jakarta" ||
		result.Items[0].TrainingID == nil || !strings.Contains(result.Items[0].Description, "Autumn passing block") {
		t.Fatalf("unexpected events: %+v", result.Items)
	}
	if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "Passing lanes") {
		t.Fatalf("the HIGH session before the match should be flagged: %v", result.Warnings)
	}
	// The plans need 14 bibs; the academy owns 10, exactly as the calendar reports it.
	if len(result.Items[0].Warnings) != 1 || result.Items[0].Warnings[0].Name != "bibs" {
		t.Fatalf("equipment warnings come from the shared calendar path: %+v", result.Items[0].Warnings)
	}
	if n := f.count(t, `SELECT count(*) FROM training_sessions WHERE organization_id=$1 AND id = ANY($2::uuid[]) AND status='SCHEDULED'`, f.org, []string{t1, t2, t3}); n != 3 {
		t.Fatalf("scheduled sessions must be SCHEDULED, got %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='calendar.created' AND metadata->>'training_id' = ANY($2::text[])`, f.org, []string{t1, t2, t3}); n != 3 {
		t.Fatalf("each event is audited by the calendar path, got %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='curriculum.scheduled' AND resource_id=$2`, f.org, c.ID); n != 1 {
		t.Fatal("the confirmation is audited once")
	}
	expectError(t, confirm(409, good1), "already scheduled")

	var after Preview
	head.do("POST", path+"/schedule/preview", previewBody, 200, &after)
	for _, slot := range after.Slots {
		if slot.Status != "SCHEDULED" || slot.EventID == nil {
			t.Fatalf("scheduled sessions are shown, not re-planned: %+v", slot)
		}
	}
	var detail Detail
	head.do("GET", path, nil, 200, &detail)
	if session := detail.Blocks[0].Sessions[0]; session.ScheduledAt == nil || session.EventID == nil || session.Status != "SCHEDULED" {
		t.Fatalf("linked sessions carry their calendar slot: %+v", session)
	}

	// A block holding a scheduled session cannot be removed; the session itself can be unlinked.
	remaining := asInputs(detail.Blocks)[1:]
	expectError(t, head.do("PATCH", path, map[string]any{"version": 2, "blocks": remaining}, 409, nil), "scheduled or completed")
	var unlinked map[string]any
	assistant.do("DELETE", path+"/blocks/"+c.Blocks[0].ID+"/sessions/"+t1, nil, 200, &unlinked)
	if unlinked["unlinked"] != true {
		t.Fatalf("unexpected unlink response: %v", unlinked)
	}
	assistant.do("DELETE", path+"/blocks/"+c.Blocks[0].ID+"/sessions/"+t1, nil, 404, nil)
}

func TestIntegrationApproveSessionsTogether(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head, assistant := f.as(t, svc, "HEAD_COACH"), f.as(t, svc, "ASSISTANT_COACH")

	var c Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &c)
	path := "/curricula/" + c.ID
	d1 := f.training(t, f.team, "Half-turn receiving", "MEDIUM", "DRAFT")
	d2 := f.training(t, f.team, "Rondos", "LOW", "DRAFT")
	ready := f.training(t, f.team, "Passing lanes", "HIGH", "APPROVED")
	loose := f.training(t, f.team, "Not in this plan", "LOW", "DRAFT")
	for _, link := range []struct {
		block    int
		training string
	}{{0, d1}, {0, d2}, {1, ready}} {
		head.do("POST", fmt.Sprintf("%s/blocks/%s/sessions", path, c.Blocks[link.block].ID), map[string]any{"training_id": link.training}, 201, nil)
	}
	var detail Detail
	head.do("GET", path, nil, 200, &detail)
	versions := map[string]int{}
	for _, block := range detail.Blocks {
		for _, session := range block.Sessions {
			versions[session.ID] = session.Version
		}
	}
	if len(versions) != 3 || versions[d1] < 1 || versions[d2] < 1 {
		t.Fatalf("linked sessions carry their training version: %v", versions)
	}
	entry := func(id string, version int) map[string]any { return map[string]any{"id": id, "version": version} }
	approve := func(as client, want int, sessions ...map[string]any) []byte {
		return as.do("POST", path+"/sessions/approve", map[string]any{"sessions": sessions}, want, nil)
	}

	approve(assistant, 403, entry(d1, versions[d1]))
	head.do("POST", path+"/sessions/approve", map[string]any{"sessions": []any{}}, 400, nil)
	expectError(t, approve(head, 400, entry(d1, versions[d1]), entry(d1, versions[d1])), "repeats")
	expectError(t, approve(head, 400, entry(d1, 0)), "version you reviewed")
	// All or nothing: a stale version, a session outside the curriculum or one that is no
	// longer a draft refuses the whole request, naming the session.
	expectError(t, approve(head, 409, entry(d1, versions[d1]), entry(d2, versions[d2]+1)), `"Rondos" changed since you reviewed it`)
	expectError(t, approve(head, 400, entry(d1, versions[d1]), entry(loose, 1)), "not part of this curriculum")
	expectError(t, approve(head, 409, entry(d1, versions[d1]), entry(ready, versions[ready])), "only draft sessions")
	if n := f.count(t, `SELECT count(*) FROM training_sessions WHERE organization_id=$1 AND id = ANY($2::uuid[]) AND status='DRAFT'`, f.org, []string{d1, d2}); n != 2 {
		t.Fatalf("a refused request must approve nothing, but only %d of 2 sessions are still drafts", n)
	}

	var result struct {
		Items []training.Session `json:"items"`
	}
	head.do("POST", path+"/sessions/approve", map[string]any{"sessions": []any{entry(d2, versions[d2]), entry(d1, versions[d1])}}, 200, &result)
	if len(result.Items) != 2 || result.Items[0].ID != d2 || result.Items[1].ID != d1 {
		t.Fatalf("approved sessions come back in request order: %+v", result.Items)
	}
	for _, session := range result.Items {
		if session.Status != "APPROVED" || session.Version != versions[session.ID]+1 {
			t.Fatalf("each session is approved at a new version: %+v", session)
		}
	}
	if n := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='training.approved' AND resource_id = ANY($2::text[])`, f.org, []string{d1, d2}); n != 2 {
		t.Fatalf("each approval is audited like a single one, got %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='curriculum.sessions_approved' AND resource_id=$2`, f.org, c.ID); n != 1 {
		t.Fatal("the request is audited once on the curriculum")
	}
	if n := f.count(t, `SELECT count(*) FROM notifications WHERE organization_id=$1 AND user_id=$2 AND href=$3`, f.org, f.users["HEAD_COACH"], "/curriculum/"+c.ID+"/schedule"); n != 1 {
		t.Fatalf("one notification points at scheduling, got %d", n)
	}
	expectError(t, approve(head, 409, entry(d1, versions[d1]+1)), "only draft sessions")

	// A finished curriculum is history: its sessions are approved one by one, if at all.
	d3 := f.training(t, f.team, "Third-man runs", "LOW", "DRAFT")
	head.do("POST", fmt.Sprintf("%s/blocks/%s/sessions", path, c.Blocks[2].ID), map[string]any{"training_id": d3}, 201, nil)
	head.do("POST", path+"/approve", map[string]any{"version": 1}, 200, nil)
	head.do("POST", path+"/complete", map[string]any{"version": 2}, 200, nil)
	expectError(t, approve(head, 409, entry(d3, 1)), "kept as history")
}

func curriculumReply(blocks, outlines int, sources ...string) string {
	draft := draftCurriculum{
		Title: "Build-up from the back", Description: "Four weeks from receiving to playing through the first line.",
		DevelopmentObjectives: []string{"Receive on the back foot", "Play through the first line"},
		Rationale:             "Recent feedback shows the objective was not met when pressed.",
		SourceIDs:             append([]string{}, sources...),
	}
	for index := 0; index < blocks; index++ {
		block := draftBlock{Sequence: index + 1, Weeks: 1, Title: fmt.Sprintf("Week %d", index+1),
			TechnicalFocus: "Receiving", TacticalFocus: "Support angles", PhysicalFocus: "Agility in games",
			PsychologicalFocus: "Brave on the ball", SocialFocus: "Talk to the receiver", Assessment: "4v4+3 game",
			SuccessIndicators: []string{"More forward passes"}}
		for position := 0; position < outlines; position++ {
			load := "MEDIUM"
			if position == 0 {
				load = "HIGH"
			}
			block.SessionOutlines = append(block.SessionOutlines, Outline{Title: fmt.Sprintf("Session %d", position+1), Objective: "Play forward", TrainingLoad: load})
		}
		draft.Blocks = append(draft.Blocks, block)
	}
	raw, _ := json.Marshal(draft)
	return string(raw)
}

func TestIntegrationGenerateCurriculum(t *testing.T) {
	f := newFixture(t, openStore(t))
	chunk := f.knowledge(t, "Passing and build-up for U12 players: receive on the back foot and play forward through small-sided games.")
	invented := store.NewID()
	fake := newFakeGemini(t, curriculumReply(3, 2, chunk), curriculumReply(4, 2, chunk, invented))
	svc := newService(t, f, fake, 100)
	head := f.as(t, svc, "HEAD_COACH")
	request := map[string]any{"team_id": f.team, "start_date": "2026-10-05", "length": "4_WEEKS", "focus": "passing and build-up"}

	var created generated
	head.do("POST", "/curricula/generate", request, 201, &created)
	if created.Origin != "AI_GENERATED" || created.Status != "DRAFT" || created.StartDate != "2026-10-05" || created.EndDate != "2026-11-01" ||
		created.SessionsPerWeek != 2 || created.Focus != "passing and build-up" || len(created.Blocks) != 4 {
		t.Fatalf("unexpected generated curriculum: %+v", created.Curriculum)
	}
	for index, block := range created.Blocks {
		wantStart := time.Date(2026, 10, 5+7*index, 0, 0, 0, 0, time.UTC).Format(dateLayout)
		if block.StartDate != wantStart || len(block.SessionOutlines) != 2 {
			t.Fatalf("block %d: dates are server-computed and outlines kept, got %s with %d outlines", index, block.StartDate, len(block.SessionOutlines))
		}
	}
	if len(created.Citations) != 1 || created.Citations[0].ID != chunk || created.Citations[0].Scope != "ORGANIZATION" {
		t.Fatalf("only the retrieved, reauthorized source is stored: %+v", created.Citations)
	}
	if !strings.Contains(strings.Join(created.Warnings, " "), "were removed") {
		t.Fatalf("the invented source must be reported: %v", created.Warnings)
	}
	prompts := fake.calls()
	if len(prompts) != 2 {
		t.Fatalf("expected one rejected attempt and one retry, got %d calls", len(prompts))
	}
	for _, want := range []string{"source_id=" + chunk, "skill-acquisition", "Exactly 4 blocks", "Lions U12", "15 players (14 available", "Rivals"} {
		if want == "Rivals" {
			continue // no fixtures recorded in this test
		}
		if !strings.Contains(prompts[0], want) {
			t.Errorf("the prompt should contain %q", want)
		}
	}
	if !strings.Contains(prompts[1], "rejected by the platform") || !strings.Contains(prompts[1], "exactly 4 blocks") {
		t.Fatalf("the retry must explain the rejection: %s", prompts[1][len(prompts[1])-300:])
	}
	if n := f.count(t, `SELECT count(*) FROM ai_usage WHERE organization_id=$1`, f.org); n != 2 {
		t.Fatalf("each model call is recorded against the budget, got %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='curriculum.ai_generated' AND resource_id=$2`, f.org, created.ID); n != 1 {
		t.Fatal("generation is audited")
	}

	// Two invalid answers: nothing is stored and the coach gets a 502 with the reason.
	bad := newFakeGemini(t, curriculumReply(2, 2))
	badHead := f.as(t, newService(t, f, bad, 100), "HEAD_COACH")
	before := f.count(t, `SELECT count(*) FROM curricula WHERE organization_id=$1`, f.org)
	expectError(t, badHead.do("POST", "/curricula/generate", request, 502, nil), "did not pass validation")
	if after := f.count(t, `SELECT count(*) FROM curricula WHERE organization_id=$1`, f.org); after != before {
		t.Fatal("a rejected draft must not be stored")
	}

	// Permissions and input.
	f.as(t, svc, "ANALYST").do("POST", "/curricula/generate", request, 403, nil)
	far := map[string]any{"team_id": f.team, "start_date": "2028-01-03", "length": "6_WEEKS", "focus": "pressing"}
	expectError(t, head.do("POST", "/curricula/generate", far, 400, nil), "next year")
	head.do("POST", "/curricula/generate", map[string]any{"team_id": f.team, "start_date": "2026-10-05", "length": "7_WEEKS", "focus": "x y z"}, 400, nil)
	f.as(t, svc, "OUTSIDER").do("POST", "/curricula/generate", request, 403, nil)
}

func TestIntegrationGenerateUnavailable(t *testing.T) {
	f := newFixture(t, openStore(t))
	request := map[string]any{"team_id": f.team, "start_date": "2026-10-05", "length": "4_WEEKS", "focus": "passing and build-up"}
	expectError(t, f.as(t, newService(t, f, nil, 100), "HEAD_COACH").do("POST", "/curricula/generate", request, 503, nil), "GEMINI_API_KEY")

	fake := newFakeGemini(t, curriculumReply(4, 2))
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO ai_usage(id,organization_id,user_id,model) VALUES(gen_random_uuid(),$1,$2,'test-model')`, f.org, f.users["OWNER"])
		return err
	})
	expectError(t, f.as(t, newService(t, f, fake, 1), "HEAD_COACH").do("POST", "/curricula/generate", request, 429, nil), "daily AI request budget")
	if len(fake.calls()) != 0 {
		t.Fatal("an exhausted budget must not reach the model")
	}
}

func TestIntegrationDraftSessionForOutline(t *testing.T) {
	f := newFixture(t, openStore(t))
	wrongLength, _ := json.Marshal(samplePlan("Half-turn receiving", "MEDIUM", 60, 14))
	good, _ := json.Marshal(samplePlan("Half-turn receiving", "MEDIUM", 75, 14))
	fake := newFakeGemini(t, string(wrongLength), string(good))
	svc := newService(t, f, fake, 100)
	head := f.as(t, svc, "HEAD_COACH")
	var c Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &c)
	outline := fmt.Sprintf("/curricula/%s/blocks/%s/outlines/0/draft", c.ID, c.Blocks[0].ID)

	var drafted draftResponse
	head.do("POST", outline, map[string]any{"notes": "Keep the groups small"}, 201, &drafted)
	if drafted.Training.Origin != "AI_GENERATED" || drafted.Training.Status != "DRAFT" || drafted.Training.DurationMinutes != 75 ||
		drafted.Training.PlayerCount != 14 || drafted.Training.TeamID != f.team {
		t.Fatalf("unexpected drafted session: %+v", drafted.Training)
	}
	if drafted.Link.ID != drafted.Training.ID || drafted.Link.OutlineIndex == nil || *drafted.Link.OutlineIndex != 0 || drafted.Link.BlockID != c.Blocks[0].ID {
		t.Fatalf("the draft is linked to its outline: %+v", drafted.Link)
	}
	if len(drafted.Warnings) != 1 || !strings.Contains(drafted.Warnings[0], "14 bibs") {
		t.Fatalf("equipment beyond inventory is a warning: %v", drafted.Warnings)
	}
	prompts := fake.calls()
	if len(prompts) != 2 || !strings.Contains(prompts[0], "exactly 75 minutes") || !strings.Contains(prompts[0], "exactly 14 players") ||
		!strings.Contains(prompts[0], "Half-turn receiving") || !strings.Contains(prompts[0], "Keep the groups small") ||
		!strings.Contains(prompts[1], "must last exactly 75 minutes") {
		t.Fatalf("prompts did not carry the targets or the retry reason: %d calls", len(prompts))
	}
	expectError(t, head.do("POST", outline, map[string]any{}, 409, nil), "already has a session")
	if len(fake.calls()) != 2 {
		t.Fatal("a taken outline must be refused before calling the model")
	}
	head.do("POST", fmt.Sprintf("/curricula/%s/blocks/%s/outlines/9/draft", c.ID, c.Blocks[0].ID), map[string]any{}, 404, nil)
	f.as(t, svc, "ANALYST").do("POST", outline, map[string]any{}, 403, nil)
	if n := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='training.ai_drafted' AND resource_id=$2`, f.org, drafted.Training.ID); n != 1 {
		t.Fatal("the AI draft is audited")
	}
}

func TestIntegrationActiveCurriculumTool(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	tools := svc.Tools()
	if len(tools) != 1 || tools[0].Name != "get_active_curriculum" || tools[0].Parameters == nil || tools[0].Run == nil {
		t.Fatalf("unexpected tools: %+v", tools)
	}
	summary := func() map[string]any {
		var result map[string]any
		f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
			var err error
			result, err = svc.activeSummary(ctx, tx, f.team)
			return err
		})
		raw, _ := json.Marshal(result)
		var decoded map[string]any
		_ = json.Unmarshal(raw, &decoded)
		return decoded
	}
	if got := summary(); got["curriculum"] != nil || !strings.Contains(got["note"].(string), "no curriculum") {
		t.Fatalf("no curriculum yet: %v", got)
	}
	head := f.as(t, svc, "HEAD_COACH")
	body := threeWeeks(f.team)
	body["start_date"] = "2026-09-28"
	blocks := body["blocks"].([]map[string]any)
	blocks[0]["start_date"] = "2026-09-28"
	var c Detail
	head.do("POST", "/curricula", body, 201, &c)
	draft := summary()
	if draft["curriculum"].(map[string]any)["is_draft"] != true || !strings.Contains(draft["note"].(string), "draft") {
		t.Fatalf("a draft is a flagged fallback: %v", draft)
	}
	head.do("POST", "/curricula/"+c.ID+"/approve", map[string]any{"version": 1}, 200, nil)
	active := summary()
	current := active["current_block"].(map[string]any)
	if active["curriculum"].(map[string]any)["is_draft"] != false || current["title"] != "Receiving" || current["session_outlines"] == nil {
		t.Fatalf("today (1 Oct) is in the first block: %v", active)
	}
	next := active["next_blocks"].([]any)
	if len(next) != 2 || next[0].(map[string]any)["title"] != "Passing" {
		t.Fatalf("the following blocks are listed: %v", next)
	}
}

// The calendar endpoint now goes through the shared creation path; its behaviour must not change.
func TestIntegrationCalendarEndpointUnchanged(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head := f.as(t, svc, "HEAD_COACH")
	approvedSession := f.training(t, f.team, "Rondos", "LOW", "APPROVED")
	draftSession := f.training(t, f.team, "Draft", "LOW", "DRAFT")
	event := map[string]any{"team_id": f.team, "training_id": approvedSession, "title": "Rondos", "event_type": "TRAINING",
		"starts_at": "2026-10-06T17:30:00+07:00", "ends_at": "2026-10-06T18:45:00+07:00", "timezone": "Asia/Jakarta"}
	var created calendar.Event
	head.do("POST", "/calendar/events", event, 201, &created)
	if created.Version != 1 || created.TrainingID == nil || len(created.Warnings) != 1 {
		t.Fatalf("unexpected event: %+v", created)
	}
	if n := f.count(t, `SELECT count(*) FROM training_sessions WHERE organization_id=$1 AND id=$2 AND status='SCHEDULED'`, f.org, approvedSession); n != 1 {
		t.Fatal("scheduling marks the plan SCHEDULED")
	}
	overlap := map[string]any{"team_id": f.team, "title": "Meeting", "event_type": "TEAM_MEETING",
		"starts_at": "2026-10-06T18:00:00+07:00", "ends_at": "2026-10-06T19:00:00+07:00", "timezone": "Asia/Jakarta"}
	expectError(t, head.do("POST", "/calendar/events", overlap, 409, nil), "overlapping event")
	event["training_id"], event["starts_at"], event["ends_at"] = draftSession, "2026-10-08T17:30:00+07:00", "2026-10-08T18:45:00+07:00"
	expectError(t, head.do("POST", "/calendar/events", event, 409, nil), "Only approved plans")
	update := map[string]any{"team_id": f.team, "training_id": approvedSession, "title": "Rondos (moved)", "event_type": "TRAINING",
		"starts_at": "2026-10-06T16:00:00+07:00", "ends_at": "2026-10-06T17:15:00+07:00", "timezone": "Asia/Jakarta", "version": 1}
	var moved calendar.Event
	head.do("PATCH", "/calendar/events/"+created.ID, update, 200, &moved)
	if moved.Version != 2 || moved.Title != "Rondos (moved)" {
		t.Fatalf("update not applied: %+v", moved)
	}
	expectError(t, head.do("PATCH", "/calendar/events/"+created.ID, update, 409, nil), "reload")
	head.do("POST", "/calendar/events", map[string]any{"team_id": f.team, "title": "", "event_type": "TRAINING",
		"starts_at": "2026-10-06T16:00:00+07:00", "ends_at": "2026-10-06T17:15:00+07:00", "timezone": "Asia/Jakarta"}, 400, nil)
	f.as(t, svc, "OUTSIDER").do("POST", "/calendar/events", overlap, 403, nil)
}

// A removed knowledge chunk takes its curriculum reference with it.
func TestIntegrationSourceReferencesFollowTheLibrary(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head := f.as(t, svc, "HEAD_COACH")
	var c Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &c)
	chunk := f.knowledge(t, "Rondos teach support angles.")
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		saved, err := saveSources(ctx, tx, f.org, c.ID, []string{chunk, chunk, store.NewID(), "not-a-uuid"})
		if err == nil && saved != 1 {
			err = fmt.Errorf("expected exactly one saved source, got %d", saved)
		}
		return err
	})
	var detail Detail
	head.do("GET", "/curricula/"+c.ID, nil, 200, &detail)
	if len(detail.Citations) != 1 || detail.Citations[0].ID != chunk || detail.Citations[0].Title != "Academy passing curriculum" {
		t.Fatalf("citation not resolved: %+v", detail.Citations)
	}
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `DELETE FROM document_chunks WHERE id=$1`, chunk)
		return err
	})
	head.do("GET", "/curricula/"+c.ID, nil, 200, &detail)
	if len(detail.Citations) != 0 {
		t.Fatalf("a deleted chunk must not be cited: %+v", detail.Citations)
	}
	if n := f.count(t, `SELECT count(*) FROM curriculum_source_references WHERE organization_id=$1`, f.org); n != 0 {
		t.Fatalf("the reference row follows the chunk, found %d", n)
	}
}
