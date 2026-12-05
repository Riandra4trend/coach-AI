package analytics

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/store"
)

// These run against a real PostgreSQL database migrated with this repository's migrations, as the
// non-superuser application role, so row-level security is in force. Set TEST_DATABASE_URL to a
// coach_app connection string for a disposable database.
func liveStore(t *testing.T) *store.Store {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to run the analytics database tests")
	}
	st, err := store.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Pool.Close)
	return st
}

type fixture struct {
	orgA, orgB                     string
	owner, unassigned, coach, kid  string
	ownerB                         string
	teamA1, teamA2, teamA3, teamB1 string
	p1, p2, p3                     string
	now                            time.Time
}

func (f fixture) principal(user, org, role string) auth.Principal {
	return auth.Principal{UserID: user, OrganizationID: org, Role: role}
}

func exec(t *testing.T, st *store.Store, org string, statements func(ctx context.Context, tx pgx.Tx) error) {
	t.Helper()
	if err := st.WithIdentity(context.Background(), org, "", func(tx pgx.Tx) error {
		return statements(context.Background(), tx)
	}); err != nil {
		t.Fatal(err)
	}
}

func seed(t *testing.T, st *store.Store) fixture {
	t.Helper()
	f := fixture{orgA: uuid.NewString(), orgB: uuid.NewString(), owner: uuid.NewString(), unassigned: uuid.NewString(),
		coach: uuid.NewString(), kid: uuid.NewString(), ownerB: uuid.NewString(), teamA1: uuid.NewString(),
		teamA2: uuid.NewString(), teamA3: uuid.NewString(), teamB1: uuid.NewString(), p1: uuid.NewString(),
		p2: uuid.NewString(), p3: uuid.NewString(), now: time.Now().UTC()}
	ago := func(days float64) time.Time { return f.now.Add(-time.Duration(days * float64(24*time.Hour))) }

	exec(t, st, f.orgA, func(ctx context.Context, tx pgx.Tx) error {
		for _, user := range []string{f.owner, f.unassigned, f.coach, f.kid, f.ownerB} {
			if _, err := tx.Exec(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,$3)`, user, user+"@example.test", "User "+user[:4]); err != nil {
				return err
			}
		}
		statements := []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO organizations(id,name,timezone) VALUES($1,'Academy A','Asia/Jakarta')`, []any{f.orgA}},
			{`INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER'),($1,$3,'ASSISTANT_COACH'),($1,$4,'ASSISTANT_COACH'),($1,$5,'PLAYER')`,
				[]any{f.orgA, f.owner, f.unassigned, f.coach, f.kid}},
			{`INSERT INTO teams(id,organization_id,name,age_group) VALUES($2,$1,'U13 Elite','U13'),($3,$1,'U14','U14'),($4,$1,'U15','U15')`,
				[]any{f.orgA, f.teamA1, f.teamA2, f.teamA3}},
			{`INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3)`, []any{f.orgA, f.coach, f.teamA1}},
			{`INSERT INTO players(id,organization_id,team_id,first_name,last_name,shirt_number,status) VALUES
			  ($2,$1,$5,'Dimas','Pratama',7,'AVAILABLE'),($3,$1,$5,'Dimas','Saputra',9,'AVAILABLE'),($4,$1,$5,'Budi','Santoso',4,'INACTIVE')`,
				[]any{f.orgA, f.p1, f.p2, f.p3, f.teamA1}},
		}
		for _, s := range statements {
			if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
				return fmt.Errorf("%s: %w", s.sql, err)
			}
		}
		// Matches: three completed in the default window, plus five that must be ignored.
		match := func(team string, at time.Time, opponent string, scoreFor, scoreAgainst *int, status string, passes, completed *int) (string, error) {
			id := uuid.NewString()
			_, err := tx.Exec(ctx, `INSERT INTO matches(id,organization_id,team_id,opponent,starts_at,score_for,score_against,status,
			 passes,passes_completed,shots,shots_on_target,possession,xg) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,6,3,52.5,1.25)`,
				id, f.orgA, team, opponent, at, scoreFor, scoreAgainst, status, passes, completed)
			return id, err
		}
		m1, err := match(f.teamA1, ago(5), "Garuda", ip(2), ip(0), "COMPLETED", ip(100), ip(80))
		if err != nil {
			return err
		}
		m2, err := match(f.teamA1, ago(10), "Rajawali", ip(1), ip(1), "COMPLETED", ip(0), ip(0))
		if err != nil {
			return err
		}
		if _, err = match(f.teamA1, ago(15), "Elang", ip(0), ip(2), "SCHEDULED", ip(200), ip(150)); err != nil {
			return err
		}
		for _, ignored := range []struct {
			at     time.Time
			score  *int
			status string
		}{{f.now.Add(72 * time.Hour), ip(3), "SCHEDULED"}, {ago(20), nil, "SCHEDULED"}, {ago(25), ip(4), "CANCELLED"},
			{ago(26), ip(1), "POSTPONED"}, {ago(200), ip(5), "COMPLETED"}} {
			if _, err = match(f.teamA1, ignored.at, "Ignored", ignored.score, ip(0), ignored.status, nil, nil); err != nil {
				return err
			}
		}
		mA2, err := match(f.teamA2, ago(8), "Harimau", ip(3), ip(0), "COMPLETED", nil, nil)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO player_match_stats(organization_id,match_id,player_id,started,minutes,goals,assists,passes,passes_completed,duels,duels_won,shots)
		 VALUES($1,$2,$4,true,90,1,0,40,32,10,7,3),($1,$3,$4,true,60,0,1,NULL,NULL,NULL,NULL,1),($1,$2,$5,false,0,0,0,NULL,NULL,NULL,NULL,NULL),
		 ($1,$6,$4,true,45,2,0,NULL,NULL,NULL,NULL,4)`, f.orgA, m1, m2, f.p1, f.p2, mA2); err != nil {
			return err
		}

		// Training: dated by calendar event, feedback, or creation.
		session := func(title, objective, load, status string, created time.Time) (string, error) {
			id := uuid.NewString()
			_, err := tx.Exec(ctx, `INSERT INTO training_sessions(id,organization_id,team_id,title,primary_objective,duration_minutes,
			 training_load,player_count,origin,status,plan,created_by,created_at) VALUES($1,$2,$3,$4,$5,90,$6,16,'COACH_CREATED',$7,'{}',$8,$9)`,
				id, f.orgA, f.teamA1, title, objective, load, status, f.owner, created)
			return id, err
		}
		event := func(training string, starts time.Time) error {
			_, err := tx.Exec(ctx, `INSERT INTO calendar_events(organization_id,team_id,training_id,title,event_type,starts_at,ends_at,timezone,created_by)
			 VALUES($1,$2,$3,'Training','TRAINING',$4,$5,'Asia/Jakarta',$6)`, f.orgA, f.teamA1, training, starts, starts.Add(90*time.Minute), f.owner)
			return err
		}
		feedback := func(training string, attendance, minutes, rpe int, achieved bool, at time.Time) error {
			_, err := tx.Exec(ctx, `INSERT INTO training_feedback(organization_id,training_id,attendance,actual_duration,rpe,objective_achieved,created_by,created_at)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, f.orgA, training, attendance, minutes, rpe, achieved, f.owner, at)
			return err
		}
		s1, err := session("Build-up from the back", "Play out under pressure", "HIGH", "COMPLETED", ago(30))
		if err != nil {
			return err
		}
		if err = event(s1, ago(7)); err != nil {
			return err
		}
		// Two feedback rows: only the latest counts towards load.
		if err = feedback(s1, 12, 60, 5, false, ago(6.9)); err != nil {
			return err
		}
		if err = feedback(s1, 14, 90, 7, true, ago(6.8)); err != nil {
			return err
		}
		s2, err := session("Finishing", "Shooting in the box", "MEDIUM", "SCHEDULED", ago(20))
		if err != nil {
			return err
		}
		if err = event(s2, ago(3)); err != nil {
			return err
		}
		if _, err = session("Transition", "Counter-attack", "HIGH", "DRAFT", ago(1)); err != nil {
			return err
		}
		if _, err = session("Tendangan sudut", "Situasi bola mati", "LOW", "APPROVED", ago(2)); err != nil {
			return err
		}
		s5, err := session("Tuesday session", "Team", "LOW", "COMPLETED", ago(300))
		if err != nil {
			return err
		}
		if err = feedback(s5, 16, 75, 4, true, ago(12)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO training_attendance(organization_id,training_id,player_id,status)
		 VALUES($1,$2,$3,'PRESENT'),($1,$2,$4,'LATE'),($1,$2,$5,'ABSENT'),($1,$6,$3,'PRESENT'),($1,$6,$4,'EXCUSED')`,
			f.orgA, s1, f.p1, f.p2, f.p3, s5); err != nil {
			return err
		}

		// Curriculum: one active block overlapping the window, one archived curriculum ignored.
		active, archived := uuid.NewString(), uuid.NewString()
		today := f.now.In(mustJakarta()).Format(time.DateOnly)
		if _, err = tx.Exec(ctx, `INSERT INTO curricula(id,organization_id,team_id,title,start_date,end_date,status) VALUES
		 ($1,$3,$4,'Autumn',($5::date-40),($5::date+40),'ACTIVE'),($2,$3,$4,'Old',($5::date-40),($5::date+40),'ARCHIVED')`,
			active, archived, f.orgA, f.teamA1, today); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO curriculum_blocks(organization_id,curriculum_id,sequence,title,start_date,end_date,technical_focus,tactical_focus)
		 VALUES($1,$2,1,'Block 1',($4::date-20),($4::date+20),'Receiving on the half turn','Width in build-up'),
		 ($1,$3,1,'Old block',($4::date-20),($4::date+20),'Ignored','Ignored')`, f.orgA, active, archived, today); err != nil {
			return err
		}

		// Development record for Dimas Pratama.
		if _, err = tx.Exec(ctx, `INSERT INTO player_assessments(organization_id,player_id,assessed_at,assessor_id,technical)
		 VALUES($1,$2,$3,$4,'{"passing":4}'),($1,$2,$5,$4,'{"passing":3}')`, f.orgA, f.p1, ago(30), f.owner, ago(100)); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO player_development_goals(organization_id,player_id,title,success_metrics)
		 VALUES($1,$2,'Scan before receiving','["Checks shoulder twice"]')`, f.orgA, f.p1); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO coach_observations(organization_id,team_id,player_id,category,observation,created_by,created_at)
		 VALUES($1,$2,$3,'TECHNICAL','Good first touch',$4,$5),($1,$2,$3,'TACTICAL','Found width',$4,$6),($1,$2,$3,'TACTICAL','Old',$4,$7)`,
			f.orgA, f.teamA1, f.p1, f.owner, ago(4), ago(9), ago(200))
		return err
	})
	exec(t, st, f.orgB, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO organizations(id,name) VALUES($1,'Academy B')`, f.orgB); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER')`, f.orgB, f.ownerB); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO teams(id,organization_id,name,age_group) VALUES($1,$2,'B team','U13')`, f.teamB1, f.orgB)
		return err
	})
	return f
}

func mustJakarta() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		panic(err)
	}
	return loc
}

type fakeModel struct {
	available bool
	response  string
	err       error
	prompt    string
}

func (m *fakeModel) Available() bool { return m.available }
func (m *fakeModel) Generate(_ context.Context, _ auth.Principal, _, prompt string, _ *genai.Schema, out any) error {
	m.prompt = prompt
	if m.err != nil {
		return m.err
	}
	return json.Unmarshal([]byte(m.response), out)
}

func router(s *Service) http.Handler {
	r := chi.NewRouter()
	r.Route("/api/v1/organizations/{org}", func(r chi.Router) { s.Routes(r) })
	return r
}

func call(t *testing.T, h http.Handler, p auth.Principal, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, "/api/v1/organizations/"+p.OrganizationID+path, reader)
	req = req.WithContext(auth.WithPrincipal(req.Context(), p))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: invalid JSON %q", method, path, rec.Body.String())
	}
	return rec.Code, out
}

// dig walks a decoded JSON document: dig(doc, "record", "played").
func dig(t *testing.T, value any, path ...any) any {
	t.Helper()
	for _, step := range path {
		switch key := step.(type) {
		case string:
			m, ok := value.(map[string]any)
			if !ok {
				t.Fatalf("expected object at %v", step)
			}
			value = m[key]
		case int:
			list, ok := value.([]any)
			if !ok || key >= len(list) {
				t.Fatalf("expected list with index %d", key)
			}
			value = list[key]
		}
	}
	return value
}

func num(t *testing.T, value any, path ...any) float64 {
	t.Helper()
	n, ok := dig(t, value, path...).(float64)
	if !ok {
		t.Fatalf("expected a number at %v, got %v", path, dig(t, value, path...))
	}
	return n
}

func TestTeamAnalyticsAgainstDatabase(t *testing.T) {
	st := liveStore(t)
	f := seed(t, st)
	s := New(config.Config{}, st, nil)
	h := router(s)
	owner := f.principal(f.owner, f.orgA, "OWNER")

	code, body := call(t, h, owner, "GET", "/analytics/team?team_id="+f.teamA1, nil)
	if code != 200 {
		t.Fatalf("team analytics: %d %v", code, body)
	}
	if dig(t, body, "window", "timezone") != "Asia/Jakarta" || num(t, body, "window", "days") != 90 {
		t.Fatalf("default window: %v", body["window"])
	}
	if num(t, body, "record", "played") != 3 || num(t, body, "record", "won") != 1 || num(t, body, "record", "drawn") != 1 ||
		num(t, body, "record", "lost") != 1 || num(t, body, "record", "goals_for") != 3 || num(t, body, "record", "clean_sheets") != 1 {
		t.Fatalf("record: %v", body["record"])
	}
	if len(dig(t, body, "matches").([]any)) != 3 || dig(t, body, "matches", 0, "opponent") != "Elang" {
		t.Fatalf("matches oldest first, ignored ones excluded: %v", body["matches"])
	}
	if dig(t, body, "matches", 1, "pass_completion") != nil {
		t.Fatal("a match with zero passes must have null pass completion")
	}
	// Pooled over the two matches that attempted passes: 230 / 300.
	if num(t, body, "averages", "pass_completion", "value") != 76.7 || num(t, body, "averages", "pass_completion", "n") != 2 {
		t.Fatalf("pass completion: %v", dig(t, body, "averages", "pass_completion"))
	}
	if dig(t, body, "trend", "method") != "last_k_vs_previous_k" || num(t, body, "trend", "k") != 1 {
		t.Fatalf("trend: %v", body["trend"])
	}
	training := dig(t, body, "training")
	if num(t, training, "sessions") != 5 || num(t, training, "programme_sessions") != 4 || num(t, training, "delivered_sessions") != 2 ||
		num(t, training, "feedback_missing") != 1 || num(t, training, "by_status", "DRAFT") != 1 {
		t.Fatalf("training counts: %v", training)
	}
	// Latest feedback per session only: 7 x 90 and 4 x 75, never the superseded 5 x 60.
	var load float64
	for _, week := range dig(t, training, "weekly_load").([]any) {
		if v, ok := dig(t, week, "srpe_load").(float64); ok {
			load += v
		}
	}
	if load != 630+300 {
		t.Fatalf("sRPE total: %v", load)
	}
	if num(t, training, "attendance", "squad_size") != 2 || num(t, training, "attendance", "recorded_sessions") != 2 ||
		num(t, training, "attendance", "sessions_above_squad") != 2 {
		t.Fatalf("attendance: %v", dig(t, training, "attendance"))
	}
	players := dig(t, training, "attendance", "players").([]any)
	rates := map[string]float64{}
	for _, item := range players {
		id := dig(t, item, "player", "id").(string)
		if v, ok := dig(t, item, "rate", "value").(float64); ok {
			rates[id] = v
		}
	}
	if rates[f.p1] != 100 || rates[f.p2] != 50 || rates[f.p3] != 0 {
		t.Fatalf("per-player attendance (late attends, excused does not): %v", rates)
	}
	balance := dig(t, training, "balance")
	if num(t, balance, "n") != 4 || num(t, balance, "unclassified") != 1 || dig(t, balance, "method") != "keyword" {
		t.Fatalf("balance: %v", balance)
	}
	if num(t, balance, "recent_counts", "SET_PIECES") != 1 || num(t, balance, "recent_counts", "BUILD_UP") != 1 {
		t.Fatalf("Indonesian set-piece session must classify: %v", dig(t, balance, "recent_counts"))
	}
	focus := dig(t, body, "development_focus")
	if num(t, focus, "n") != 1 || num(t, focus, "curricula") != 1 || num(t, focus, "domains", 0, "share_pct") != 50 {
		t.Fatalf("development focus (archived ignored): %v", focus)
	}

	// A narrower explicit window.
	today := f.now.In(mustJakarta())
	from := today.AddDate(0, 0, -6).Format(time.DateOnly)
	code, body = call(t, h, owner, "GET", "/analytics/team?team_id="+f.teamA1+"&from="+from+"&to="+today.Format(time.DateOnly), nil)
	if code != 200 || num(t, body, "record", "played") != 1 || num(t, body, "window", "days") != 7 {
		t.Fatalf("7-day window: %d %v", code, body["record"])
	}
}

func TestAnalyticsValidationAndAccess(t *testing.T) {
	st := liveStore(t)
	f := seed(t, st)
	h := router(New(config.Config{}, st, nil))
	owner := f.principal(f.owner, f.orgA, "OWNER")

	for _, path := range []string{
		"/analytics/team",
		"/analytics/team?team_id=not-a-uuid",
		"/analytics/team?team_id=" + f.teamA1 + "&from=2026-13-01",
		"/analytics/team?team_id=" + f.teamA1 + "&from=2026-02-01&to=2026-01-01",
		"/analytics/team?team_id=" + f.teamA1 + "&from=2024-01-01&to=2026-01-01",
		"/analytics/players",
		"/analytics/players/not-a-uuid",
	} {
		if code, body := call(t, h, owner, "GET", path, nil); code != 400 || body["error"] == "" {
			t.Fatalf("%s: want 400, got %d %v", path, code, body)
		}
	}

	cases := []struct {
		name string
		p    auth.Principal
		path string
		want int
	}{
		{"unassigned assistant coach", f.principal(f.unassigned, f.orgA, "ASSISTANT_COACH"), "/analytics/team?team_id=" + f.teamA1, 403},
		{"assigned assistant coach", f.principal(f.coach, f.orgA, "ASSISTANT_COACH"), "/analytics/team?team_id=" + f.teamA1, 200},
		{"assigned coach, other team", f.principal(f.coach, f.orgA, "ASSISTANT_COACH"), "/analytics/players?team_id=" + f.teamA2, 403},
		{"player role", f.principal(f.kid, f.orgA, "PLAYER"), "/analytics/team?team_id=" + f.teamA1, 403},
		{"other organization's team", f.principal(f.ownerB, f.orgB, "OWNER"), "/analytics/team?team_id=" + f.teamA1, 403},
		{"other organization's player list", f.principal(f.ownerB, f.orgB, "OWNER"), "/analytics/players?team_id=" + f.teamA1, 403},
		{"other organization's player", f.principal(f.ownerB, f.orgB, "OWNER"), "/analytics/players/" + f.p1, 404},
		{"unassigned coach, player detail", f.principal(f.unassigned, f.orgA, "ASSISTANT_COACH"), "/analytics/players/" + f.p1, 403},
		{"own organization, empty team", f.principal(f.ownerB, f.orgB, "OWNER"), "/analytics/team?team_id=" + f.teamB1, 200},
	}
	for _, tc := range cases {
		code, body := call(t, h, tc.p, "GET", tc.path, nil)
		if code != tc.want {
			t.Fatalf("%s: want %d, got %d %v", tc.name, tc.want, code, body)
		}
		if tc.name == "own organization, empty team" {
			if num(t, body, "record", "played") != 0 || dig(t, body, "averages", "possession", "value") != nil ||
				dig(t, body, "training", "attendance", "rate_pct", "value") != nil {
				t.Fatalf("an empty team must report zero counts and null averages: %v", body)
			}
		}
	}
}

func TestPlayerAnalyticsAgainstDatabase(t *testing.T) {
	st := liveStore(t)
	f := seed(t, st)
	h := router(New(config.Config{}, st, nil))
	owner := f.principal(f.owner, f.orgA, "OWNER")

	code, body := call(t, h, owner, "GET", "/analytics/players?team_id="+f.teamA1, nil)
	if code != 200 {
		t.Fatalf("players: %d %v", code, body)
	}
	items := dig(t, body, "items").([]any)
	if len(items) != 3 || num(t, body, "recorded_sessions") != 2 {
		t.Fatalf("items: %v", body)
	}
	byID := map[string]any{}
	for _, item := range items {
		byID[dig(t, item, "player", "id").(string)] = item
	}
	p1 := byID[f.p1]
	if num(t, p1, "appearances") != 2 || num(t, p1, "starts") != 2 || num(t, p1, "minutes") != 150 || num(t, p1, "goals") != 1 ||
		num(t, p1, "assists") != 1 || num(t, p1, "pass_completion", "value") != 80 || num(t, p1, "pass_completion", "n") != 1 ||
		num(t, p1, "duels_won_pct", "value") != 70 || num(t, p1, "shots", "value") != 4 || num(t, p1, "training_attendance", "value") != 100 {
		t.Fatalf("p1 (team matches only, U14 match excluded): %v", p1)
	}
	if dig(t, p1, "latest_assessment_at") == nil || dig(t, byID[f.p2], "latest_assessment_at") != nil {
		t.Fatal("latest assessment date")
	}
	if p2 := byID[f.p2]; num(t, p2, "matches_recorded") != 1 || num(t, p2, "appearances") != 0 || dig(t, p2, "pass_completion", "value") != nil {
		t.Fatalf("unused substitute: %v", p2)
	}

	code, body = call(t, h, owner, "GET", "/analytics/players/"+f.p1, nil)
	if code != 200 {
		t.Fatalf("player detail: %d %v", code, body)
	}
	if len(dig(t, body, "matches").([]any)) != 3 || num(t, body, "summary", "goals") != 3 {
		t.Fatalf("an owner sees the player's U14 match too: %v", body["matches"])
	}
	if len(dig(t, body, "assessments").([]any)) != 2 || num(t, body, "assessments", 0, "technical", "passing") != 4 {
		t.Fatalf("assessments newest first, all time: %v", body["assessments"])
	}
	if len(dig(t, body, "development_goals").([]any)) != 1 || num(t, body, "observations", "n") != 2 {
		t.Fatalf("goals and observations in window: %v %v", body["development_goals"], body["observations"])
	}
	if num(t, body, "training_attendance", "recorded") != 2 || num(t, body, "training_attendance", "rate", "value") != 100 {
		t.Fatalf("player attendance: %v", body["training_attendance"])
	}

	coach := f.principal(f.coach, f.orgA, "ASSISTANT_COACH")
	code, body = call(t, h, coach, "GET", "/analytics/players/"+f.p1, nil)
	if code != 200 || len(dig(t, body, "matches").([]any)) != 2 {
		t.Fatalf("a coach assigned only to U13 must not see the U14 match: %d %v", code, body["matches"])
	}
}

func TestInsightsAgainstDatabase(t *testing.T) {
	st := liveStore(t)
	f := seed(t, st)
	s := New(config.Config{}, st, nil)
	h := router(s)
	owner := f.principal(f.owner, f.orgA, "OWNER")
	request := map[string]string{"team_id": f.teamA1}

	if code, body := call(t, h, owner, "POST", "/analytics/insights", request); code != 503 || body["code"] != ai.CodeUnconfigured ||
		strings.Contains(body["error"].(string), "GEMINI_API_KEY") {
		t.Fatalf("no key configured: %d %v", code, body)
	}

	model := &fakeModel{available: true, response: `{"insights":[
	 {"title":"Pass completion is climbing","detail":"76.7% over 2 matches.","metric_keys":["avg.pass_completion","trend.pass_completion.change"],"kind":"STRENGTH","suggested_action":"Keep the rondo block."},
	 {"title":"Invented","detail":"x","metric_keys":["avg.pressing_intensity"],"kind":"STRENGTH","suggested_action":"x"},
	 {"title":"Wrong kind","detail":"x","metric_keys":["record.played"],"kind":"WEAKNESS","suggested_action":"x"},
	 {"title":"Feedback gaps","detail":"1 past session has no feedback.","metric_keys":["training.feedback_missing"],"kind":"DATA_GAP","suggested_action":"Record feedback after each session."}]}`}
	s.model = model
	code, body := call(t, h, owner, "POST", "/analytics/insights", request)
	if code != 200 {
		t.Fatalf("insights: %d %v", code, body)
	}
	if len(dig(t, body, "insights").([]any)) != 2 || num(t, body, "dropped") != 2 {
		t.Fatalf("unsupported insights must be dropped: %v", body["insights"])
	}
	if num(t, body, "metrics", "record.played", "value") != 3 || dig(t, body, "metrics", "avg.pass_completion", "label") == "" {
		t.Fatalf("metrics snapshot: %v", dig(t, body, "metrics", "record.played"))
	}
	if strings.Contains(model.prompt, "Dimas") || strings.Contains(model.prompt, "U13 Elite") {
		t.Fatal("the prompt must not contain player or team names")
	}
	var audited int
	exec(t, st, f.orgA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='analytics.insights_generated'
		 AND resource_id=$2 AND actor_id=$3`, f.orgA, f.teamA1, f.owner).Scan(&audited)
	})
	if audited != 1 {
		t.Fatalf("insight generation must be audited once, got %d", audited)
	}

	model.response = `{"insights":[{"title":"x","detail":"x","metric_keys":["nope"],"kind":"STRENGTH","suggested_action":"x"}]}`
	if code, _ := call(t, h, owner, "POST", "/analytics/insights", request); code != 502 {
		t.Fatalf("all insights invalid: %d", code)
	}
	model.err = ai.ErrBudget
	if code, body := call(t, h, owner, "POST", "/analytics/insights", request); code != 429 || body["error"] != ai.ErrBudget.Error() {
		t.Fatalf("budget: %d %v", code, body)
	}
	// The assistant returns a model failure as an upstream error carrying the coach's sentence.
	model.err = apperr.Wrap(apperr.KindUpstream, messages.ModelTimeout, context.DeadlineExceeded)
	if code, body := call(t, h, owner, "POST", "/analytics/insights", request); code != 502 || !strings.HasPrefix(body["error"].(string), "The assistant took too long") {
		t.Fatalf("model failure: %d %v", code, body)
	}
	model.err = nil

	if code, body := call(t, h, owner, "POST", "/analytics/insights", map[string]string{"team_id": f.teamA3}); code != 422 {
		t.Fatalf("empty team must be 422: %d %v", code, body)
	}
	if code, _ := call(t, h, owner, "POST", "/analytics/insights", map[string]any{"team_id": f.teamA1, "extra": true}); code != 400 {
		t.Fatalf("unknown fields: %d", code)
	}
	if code, _ := call(t, h, f.principal(f.ownerB, f.orgB, "OWNER"), "POST", "/analytics/insights", request); code != 403 {
		t.Fatalf("cross-tenant insights: %d", code)
	}
	if code, _ := call(t, h, f.principal(f.kid, f.orgA, "PLAYER"), "POST", "/analytics/insights", request); code != 403 {
		t.Fatalf("player role insights: %d", code)
	}
	noAI := auth.Principal{UserID: f.owner, OrganizationID: f.orgA, Role: "HEAD_COACH", Permissions: []string{"team:read"}}
	if code, _ := call(t, h, noAI, "POST", "/analytics/insights", request); code != 403 {
		t.Fatalf("insights need ai:use: %d", code)
	}
}

func toolQuery(st *store.Store, p auth.Principal, teamID string) queryFunc {
	return func(ctx context.Context, fn func(tx pgx.Tx) error) error {
		ctx = auth.WithPrincipal(ctx, p)
		return st.WithIdentity(ctx, p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
			if err := auth.CheckTeam(ctx, tx, teamID); err != nil {
				return err
			}
			return fn(tx)
		})
	}
}

func TestToolsAgainstDatabase(t *testing.T) {
	st := liveStore(t)
	f := seed(t, st)
	s := New(config.Config{}, st, nil)
	owner := f.principal(f.owner, f.orgA, "OWNER")
	ctx := context.Background()
	query := toolQuery(st, owner, f.teamA1)

	existing := map[string]bool{"get_team_profile": true, "get_recent_training": true, "get_training_focus_distribution": true,
		"get_upcoming_schedule": true, "get_recent_matches": true, "get_player_list": true, "get_recent_observations": true,
		"get_training_feedback": true, "get_equipment_inventory": true, "search_knowledge_base": true}
	for _, tool := range s.Tools() {
		if existing[tool.Name] || tool.Parameters == nil || tool.Run == nil || tool.Description == "" {
			t.Fatalf("tool %s collides or is incomplete", tool.Name)
		}
		existing[tool.Name] = true
	}

	trend, err := s.performanceTrend(ctx, owner, f.teamA1, query, map[string]any{"days": float64(30)})
	if err != nil || trend["record"].(Record).Played != 3 || len(trend["recent_matches"].([]map[string]any)) != 3 {
		t.Fatalf("performance trend: %v %v", err, trend)
	}
	if trend["recent_matches"].([]map[string]any)[0]["opponent"] != "Garuda" {
		t.Fatal("recent matches must be newest first")
	}
	attendance, err := s.attendanceSummary(ctx, owner, f.teamA1, query, map[string]any{})
	if err != nil || attendance["active_squad_size"] != 2 || len(attendance["players"].([]map[string]any)) != 3 {
		t.Fatalf("attendance: %v %v", err, attendance)
	}
	load, err := s.loadTrend(ctx, owner, f.teamA1, query, map[string]any{"weeks": float64(4)})
	if err != nil || len(load["weeks"].([]WeekLoad)) != 4 {
		t.Fatalf("load trend: %v %v", err, load)
	}
	balance, err := s.trainingBalance(ctx, owner, f.teamA1, query, map[string]any{"days": float64(400)})
	if err != nil || balance["programme_sessions"] != 4 {
		t.Fatalf("balance: %v %v", err, balance)
	}

	ambiguous, err := s.playerTrend(ctx, owner, f.teamA1, query, map[string]any{"player": "dimas"})
	if err != nil || ambiguous["ambiguous"] != true || len(ambiguous["candidates"].([]map[string]any)) != 2 {
		t.Fatalf("two players called Dimas: %v %v", err, ambiguous)
	}
	byNumber, err := s.playerTrend(ctx, owner, f.teamA1, query, map[string]any{"player": float64(7)})
	if err != nil || byNumber["found"] != true || byNumber["match_summary"].(PlayerMatchSummary).Goals != 3 {
		t.Fatalf("shirt number 7: %v %v", err, byNumber)
	}
	exact, err := s.playerTrend(ctx, owner, f.teamA1, query, map[string]any{"player": "Dimas Saputra"})
	if err != nil || exact["found"] != true {
		t.Fatalf("full name: %v %v", err, exact)
	}
	missing, err := s.playerTrend(ctx, owner, f.teamA1, query, map[string]any{"player": "Zidane"})
	if err != nil || missing["found"] != false || missing["note"] == nil {
		t.Fatalf("no match: %v %v", err, missing)
	}
	if _, err := s.playerTrend(ctx, owner, f.teamA1, query, map[string]any{}); err == nil {
		t.Fatal("a missing player argument must be an error the model can read")
	}

	outsider := f.principal(f.unassigned, f.orgA, "ASSISTANT_COACH")
	if _, err := s.performanceTrend(ctx, outsider, f.teamA1, toolQuery(st, outsider, f.teamA1), map[string]any{}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("tools must respect team access: %v", err)
	}
}
