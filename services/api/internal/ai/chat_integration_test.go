package ai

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

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/store"
)

// These tests run the chat handlers against a real PostgreSQL with row-level security, as the
// application role, with a contract double in place of Gemini. Point TEST_DATABASE_URL at the
// coach_app role on a migrated test database.

type chatBed struct {
	db           *store.Store
	principal    auth.Principal
	team         string
	otherTeam    string
	conversation string
	handler      http.Handler
	prefix       string
}

func (b *chatBed) exec(t *testing.T, fn func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	ctx := auth.WithPrincipal(context.Background(), b.principal)
	if err := b.db.WithIdentity(ctx, b.principal.OrganizationID, b.principal.UserID, func(tx pgx.Tx) error { return fn(ctx, tx) }); err != nil {
		t.Fatalf("fixture: %v", err)
	}
}

func (b *chatBed) do(t *testing.T, method, path string, body any, want int) []byte {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, b.prefix+path, reader)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	b.handler.ServeHTTP(recorder, request)
	if recorder.Code != want {
		t.Fatalf("%s %s: status %d, want %d: %s", method, path, recorder.Code, want, recorder.Body.String())
	}
	return recorder.Body.Bytes()
}

// chatGemini is a contract double for generateContent (intent classification) and
// streamGenerateContent (the answer). It records what each streamed request carried.
type chatGemini struct {
	server         *httptest.Server
	mu             sync.Mutex
	classification map[string]any
	answer         []string
	finish         string
	generateCalls  int
	histories      [][]turnRecord
	systems        []string
}

type turnRecord struct{ Role, Text string }

func newChatGemini(t *testing.T, classification map[string]any, finish string, answer ...string) *chatGemini {
	fake := &chatGemini{classification: classification, answer: answer, finish: finish}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Contents []struct {
				Role  string                  `json:"role"`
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
		usage := map[string]any{"promptTokenCount": 100, "candidatesTokenCount": 50, "totalTokenCount": 150}
		switch {
		case strings.Contains(r.URL.Path, ":streamGenerateContent"):
			record := make([]turnRecord, 0, len(body.Contents))
			for _, content := range body.Contents {
				text := ""
				if len(content.Parts) > 0 {
					text = content.Parts[0].Text
				}
				record = append(record, turnRecord{content.Role, text})
			}
			fake.mu.Lock()
			fake.histories = append(fake.histories, record)
			if len(body.SystemInstruction.Parts) > 0 {
				fake.systems = append(fake.systems, body.SystemInstruction.Parts[0].Text)
			}
			fake.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			for index, text := range fake.answer {
				candidate := map[string]any{"content": map[string]any{"role": "model", "parts": []map[string]any{{"text": text}}}}
				if index == len(fake.answer)-1 {
					candidate["finishReason"] = fake.finish
				}
				chunk, _ := json.Marshal(map[string]any{"candidates": []any{candidate}, "usageMetadata": usage, "modelVersion": "test-model"})
				fmt.Fprintf(w, "data: %s\n\n", chunk)
			}
		case strings.Contains(r.URL.Path, ":generateContent"):
			fake.mu.Lock()
			fake.generateCalls++
			fake.mu.Unlock()
			reply, _ := json.Marshal(fake.classification)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []map[string]any{{
					"content":      map[string]any{"role": "model", "parts": []map[string]any{{"text": string(reply)}}},
					"finishReason": "STOP",
				}},
				"usageMetadata": usage, "modelVersion": "test-model",
			})
		default:
			http.Error(w, "unexpected path "+r.URL.Path, 404)
		}
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

// newChatBed creates an organization in Jakarta with a Tuesday/Thursday team, a second team,
// an owner and one conversation, and mounts the assistant routes behind the owner.
func newChatBed(t *testing.T, gemini *chatGemini) *chatBed {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to the coach_app role on a migrated test database to run the chat integration tests")
	}
	db, err := store.New(context.Background(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(db.Pool.Close)
	b := &chatBed{db: db, team: store.NewID(), otherTeam: store.NewID(), conversation: store.NewID(),
		principal: auth.Principal{UserID: store.NewID(), OrganizationID: store.NewID(), Role: "OWNER"}}
	ctx := context.Background()
	if err := db.WithIdentity(ctx, "", "", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,'Owner')`, b.principal.UserID, b.principal.UserID+"@example.test")
		return err
	}); err != nil {
		t.Fatalf("user: %v", err)
	}
	b.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		org := b.principal.OrganizationID
		if _, err := tx.Exec(ctx, `INSERT INTO organizations(id,name,timezone) VALUES($1,'Chat Academy','Asia/Jakarta')`, org); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER')`, org, b.principal.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO teams(id,organization_id,name,age_group,training_days,duration_minutes)
		 VALUES($1,$2,'Lions U12','U12','{TUESDAY,THURSDAY}',75),($3,$2,'Tigers U14','U14','{MONDAY}',90)`, b.team, org, b.otherTeam); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO conversations(id,organization_id,team_id,title,created_by) VALUES($1,$2,$3,'Plan',$4)`,
			b.conversation, org, b.team, b.principal.UserID)
		return err
	})
	cfg := config.Config{Env: "test", IndexVersion: "v1", GeminiModel: "test-model", GeminiEmbeddingModel: "test-embed",
		EmbeddingDimensions: 768, AIRequestsPerDay: 100, GeminiAPIKey: "test-key", GeminiBaseURL: gemini.server.URL}
	service, err := New(context.Background(), cfg, db)
	if err != nil {
		t.Fatalf("ai service: %v", err)
	}
	router := chi.NewRouter()
	router.Route("/api/v1/organizations/{org}", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req.WithContext(auth.WithPrincipal(req.Context(), b.principal)))
			})
		})
		service.Routes(r)
	})
	b.handler = router
	b.prefix = "/api/v1/organizations/" + b.principal.OrganizationID
	return b
}

type sseEvent struct {
	Name string
	Data json.RawMessage
}

func parseEvents(t *testing.T, body []byte) []sseEvent {
	t.Helper()
	var events []sseEvent
	for _, block := range strings.Split(strings.TrimSpace(string(body)), "\n\n") {
		name, data, ok := strings.Cut(block, "\ndata: ")
		if !ok || !strings.HasPrefix(name, "event: ") {
			t.Fatalf("malformed event %q", block)
		}
		events = append(events, sseEvent{Name: strings.TrimPrefix(name, "event: "), Data: json.RawMessage(data)})
	}
	return events
}

// Rows written before persist used clock_timestamp() share a created_at within each question
// and answer pair; here every answer also has an identifier that sorts before its question's.
func TestChatOrderingCurriculumSuggestionAndLink(t *testing.T) {
	gemini := newChatGemini(t, map[string]any{
		"intents": []string{"CURRICULUM_REQUEST"}, "knowledge_query": "", "wants_training_plan": true,
		"requested_duration_minutes": 0, "requested_player_count": 0,
		"wants_curriculum": true, "curriculum_weeks": 8, "curriculum_focus": "weaknesses from recent matches",
	}, "MAX_TOKENS", "## Evidence\n- Turnovers in build-up.", " A draft curriculum will appear below")
	b := newChatBed(t, gemini)
	base := time.Now().Add(-time.Hour)
	legacy := map[string]string{}
	b.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		insert := func(id, role, content string, at time.Time) error {
			_, err := tx.Exec(ctx, `INSERT INTO messages(id,organization_id,conversation_id,role,content,created_at) VALUES($1,$2,$3,$4,$5,$6)`,
				id, b.principal.OrganizationID, b.conversation, role, content, at)
			return err
		}
		for pair := 1; pair <= 6; pair++ {
			at := base.Add(time.Duration(pair) * time.Minute)
			question, answer := "ffffffff"+store.NewID()[8:], "00000000"+store.NewID()[8:]
			legacy[fmt.Sprintf("q%d", pair)], legacy[fmt.Sprintf("a%d", pair)] = question, answer
			if err := insert(question, "user", fmt.Sprintf("q%d", pair), at); err != nil {
				return err
			}
			if err := insert(answer, "assistant", fmt.Sprintf("a%d", pair), at); err != nil {
				return err
			}
		}
		// A lone answer between the first two pairs, so the twelve-message window starts with
		// two answers that must not open the history sent to the model.
		legacy["greeting"] = store.NewID()
		return insert(legacy["greeting"], "assistant", "greeting", base.Add(90*time.Second))
	})

	path := "/conversations/" + b.conversation + "/messages"
	question := "can you please create schedule for next 2 month to exercise our weakness base on our player"
	events := parseEvents(t, b.do(t, "POST", path, map[string]string{"message": question}, 200))

	names := make([]string, 0, len(events))
	var streamed strings.Builder
	for _, event := range events {
		names = append(names, event.Name)
		if event.Name == "text" {
			var chunk struct{ Text string }
			_ = json.Unmarshal(event.Data, &chunk)
			streamed.WriteString(chunk.Text)
		}
	}
	if got := strings.Join(names, ","); got != "context,text,text,text,curriculum_suggestion,done" {
		t.Fatalf("events %s", got)
	}
	if !strings.HasSuffix(streamed.String(), lengthLimitNote) {
		t.Fatalf("an answer cut by the output cap must say so: %q", streamed.String())
	}
	if gemini.generateCalls != 1 {
		t.Fatalf("a curriculum request must not also draft one session: %d generateContent calls", gemini.generateCalls)
	}

	history := gemini.histories[0]
	if history[0].Role != "user" || history[0].Text != "q2" {
		t.Fatalf("history must open with the coach's oldest question in the window, got %+v", history[0])
	}
	for index := 1; index < len(history); index++ {
		if history[index].Role == history[index-1].Role {
			t.Fatalf("history turns must alternate: %+v", history)
		}
	}
	last := history[len(history)-1]
	if len(history) != 11 || !strings.Contains(last.Text, question) || !strings.Contains(last.Text, "do NOT write a week-by-week") {
		t.Fatalf("history of %d turns, last %q", len(history), last.Text)
	}
	if !strings.Contains(gemini.systems[0], "[source:<source_id>]") {
		t.Fatal("the chat must be told the citation marker format")
	}

	var suggestion curriculumSuggestion
	if err := json.Unmarshal(events[4].Data, &suggestion); err != nil {
		t.Fatal(err)
	}
	jakarta, _ := time.LoadLocation("Asia/Jakarta")
	wantStart := nextMonday(time.Now().In(jakarta)).Format(dateLayout)
	if suggestion.Length != "8_WEEKS" || suggestion.Weeks != 8 || suggestion.Label != "8 weeks" || suggestion.StartDate != wantStart ||
		suggestion.SessionsPerWeek != 2 || suggestion.Focus != "weaknesses from recent matches" {
		t.Fatalf("suggestion %+v, want start %s", suggestion, wantStart)
	}
	if !strings.HasPrefix(suggestion.Notes, curriculumNotesHeading+"## Evidence") || strings.Contains(suggestion.Notes, "length limit") {
		t.Fatalf("notes %q", suggestion.Notes)
	}
	var done struct {
		MessageID  string  `json:"message_id"`
		TrainingID *string `json:"training_id"`
	}
	if err := json.Unmarshal(events[5].Data, &done); err != nil || done.TrainingID != nil || !auth.ValidID(done.MessageID) {
		t.Fatalf("done %s", events[5].Data)
	}

	var listed struct{ Items []Message }
	if err := json.Unmarshal(b.do(t, "GET", path, nil, 200), &listed); err != nil {
		t.Fatal(err)
	}
	order := make([]string, 0, len(listed.Items))
	for _, item := range listed.Items {
		order = append(order, item.Role[:1]+":"+strings.SplitN(item.Content, "\n", 2)[0])
	}
	want := "u:q1,a:a1,a:greeting,u:q2,a:a2,u:q3,a:a3,u:q4,a:a4,u:q5,a:a5,u:q6,a:a6,u:" + question + ",a:## Evidence"
	if got := strings.Join(order, ","); got != want {
		t.Fatalf("conversation order\n got %s\nwant %s", got, want)
	}
	answer := listed.Items[len(listed.Items)-1]
	if answer.ID != done.MessageID || answer.Metadata["curriculum_suggestion"] == nil || answer.Metadata["training_id"] != nil {
		t.Fatalf("stored answer %+v", answer)
	}
	if !listed.Items[len(listed.Items)-2].CreatedAt.Before(answer.CreatedAt) {
		t.Fatal("a new answer must be stored strictly after its question")
	}

	curriculum, foreign := store.NewID(), store.NewID()
	b.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO curricula(id,organization_id,team_id,title,start_date,end_date)
		 VALUES($1,$3,$4,'Draft','2026-10-05','2026-11-29'),($2,$3,$5,'Other team','2026-10-05','2026-11-29')`,
			curriculum, foreign, b.principal.OrganizationID, b.team, b.otherTeam)
		return err
	})
	link := func(message string) string { return path + "/" + message + "/curriculum" }
	b.do(t, "POST", link("not-an-id"), map[string]string{"curriculum_id": curriculum}, 400)
	b.do(t, "POST", link(done.MessageID), map[string]string{"curriculum_id": "nope"}, 400)
	b.do(t, "POST", "/conversations/nope/messages/"+done.MessageID+"/curriculum", map[string]string{"curriculum_id": curriculum}, 400)
	b.do(t, "POST", link(store.NewID()), map[string]string{"curriculum_id": curriculum}, 404)
	b.do(t, "POST", link(done.MessageID), map[string]string{"curriculum_id": store.NewID()}, 404)
	b.do(t, "POST", link(legacy["q3"]), map[string]string{"curriculum_id": curriculum}, 409)
	b.do(t, "POST", link(legacy["a3"]), map[string]string{"curriculum_id": curriculum}, 409)
	b.do(t, "POST", link(done.MessageID), map[string]string{"curriculum_id": foreign}, 409)

	var linked map[string]string
	if err := json.Unmarshal(b.do(t, "POST", link(strings.ToUpper(done.MessageID)), map[string]string{"curriculum_id": strings.ToUpper(curriculum)}, 200), &linked); err != nil {
		t.Fatal(err)
	}
	if linked["message_id"] != done.MessageID || linked["curriculum_id"] != curriculum {
		t.Fatalf("link response %v", linked)
	}
	if err := json.Unmarshal(b.do(t, "GET", path, nil, 200), &listed); err != nil {
		t.Fatal(err)
	}
	stored := listed.Items[len(listed.Items)-1].Metadata
	if stored["curriculum_id"] != curriculum || stored["curriculum_suggestion"] == nil {
		t.Fatalf("metadata after linking %v", stored)
	}
	// Linking takes the rights that drafting the curriculum takes, and every link is logged.
	b.principal.Role = "ANALYST"
	b.do(t, "POST", link(done.MessageID), map[string]string{"curriculum_id": curriculum}, 403)
	b.principal.Role = "OWNER"
	var logged int
	b.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action='conversation.curriculum_linked'
		 AND resource_id=$1 AND metadata->>'curriculum'=$2 AND metadata->>'previous'=''`, done.MessageID, curriculum).Scan(&logged)
	})
	if logged != 1 {
		t.Fatalf("%d audit rows for the link, want 1", logged)
	}

	// Another conversation of the same team cannot claim this answer.
	other := store.NewID()
	b.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO conversations(id,organization_id,team_id,title,created_by) VALUES($1,$2,$3,'Other',$4)`,
			other, b.principal.OrganizationID, b.team, b.principal.UserID)
		return err
	})
	b.do(t, "POST", "/conversations/"+other+"/messages/"+done.MessageID+"/curriculum", map[string]string{"curriculum_id": curriculum}, 404)

	// A conversation longer than one page still shows its newest messages, in conversation order.
	long := store.NewID()
	b.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO conversations(id,organization_id,team_id,title,created_by) VALUES($1,$2,$3,'Long',$4)`,
			long, b.principal.OrganizationID, b.team, b.principal.UserID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO messages(id,organization_id,conversation_id,role,content,created_at)
		 SELECT gen_random_uuid(),$1,$2,CASE WHEN n%2=1 THEN 'user' ELSE 'assistant' END,'m'||n,now()-interval '1 hour'+n*interval '1 second'
		 FROM generate_series(1,203) n`, b.principal.OrganizationID, long)
		return err
	})
	if err := json.Unmarshal(b.do(t, "GET", "/conversations/"+long+"/messages", nil, 200), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Items) != 200 {
		t.Fatalf("%d messages, want one page of 200", len(listed.Items))
	}
	if first, last := listed.Items[0].Content, listed.Items[199].Content; first != "m4" || last != "m203" {
		t.Fatalf("messages from %q to %q, want the newest from m4 to m203", first, last)
	}
}
