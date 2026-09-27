package analytics

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/config"
)

// TestWindowEdgesAndPlanStatus pins the window boundaries (local midnight, inclusive dates), the
// fallback dating of a session whose calendar event was cancelled, and that only curricula the
// staff have committed to (ACTIVE or COMPLETED) shape the development focus.
func TestWindowEdgesAndPlanStatus(t *testing.T) {
	st := liveStore(t)
	org, owner, team, coach, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	playerOther := uuid.NewString()
	jakarta := mustJakarta()
	// A fixed past window: 2026-03-01 .. 2026-03-31 in Asia/Jakarta (UTC+7).
	local := func(day, hour, minute int) time.Time { return time.Date(2026, 3, day, hour, minute, 0, 0, jakarta) }
	exec(t, st, org, func(ctx context.Context, tx pgx.Tx) error {
		for _, user := range []string{owner, coach} {
			if _, err := tx.Exec(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,'U')`, user, user+"@example.test"); err != nil {
				return err
			}
		}
		for _, sql := range []struct {
			q    string
			args []any
		}{
			{`INSERT INTO organizations(id,name,timezone) VALUES($1,'Edges','Asia/Jakarta')`, []any{org}},
			{`INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER'),($1,$3,'HEAD_COACH')`, []any{org, owner, coach}},
			{`INSERT INTO teams(id,organization_id,name,age_group) VALUES($2,$1,'U11','U11'),($3,$1,'U12','U12')`, []any{org, team, other}},
			{`INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3)`, []any{org, coach, team}},
			{`INSERT INTO players(id,organization_id,team_id,first_name) VALUES($1,$2,$3,'Other')`, []any{playerOther, org, other}},
		} {
			if _, err := tx.Exec(ctx, sql.q, sql.args...); err != nil {
				return err
			}
		}
		match := func(at time.Time, opponent string) error {
			_, err := tx.Exec(ctx, `INSERT INTO matches(organization_id,team_id,opponent,starts_at,score_for,score_against,status)
			 VALUES($1,$2,$3,$4,1,0,'COMPLETED')`, org, team, opponent, at)
			return err
		}
		for _, m := range []struct {
			at   time.Time
			name string
		}{
			{local(1, 0, 0), "first-midnight"}, {local(31, 23, 30), "last-late"},
			{local(1, 0, 0).Add(-time.Minute), "before"}, {time.Date(2026, 4, 1, 0, 0, 0, 0, jakarta), "after"},
		} {
			if err := match(m.at, m.name); err != nil {
				return err
			}
		}
		// Created in February, scheduled into March, then the event was cancelled and feedback
		// recorded in April: the session belongs to April, not to the cancelled March slot.
		session := uuid.NewString()
		if _, err := tx.Exec(ctx, `INSERT INTO training_sessions(id,organization_id,team_id,title,primary_objective,duration_minutes,
		 training_load,player_count,origin,status,plan,created_by,created_at) VALUES($1,$2,$3,'Rondo','Passing',60,'LOW',12,
		 'COACH_CREATED','COMPLETED','{}',$4,$5)`, session, org, team, owner, time.Date(2026, 2, 10, 9, 0, 0, 0, jakarta)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO calendar_events(organization_id,team_id,training_id,title,event_type,starts_at,ends_at,timezone,created_by,status)
		 VALUES($1,$2,$3,'Training','TRAINING',$4,$5,'Asia/Jakarta',$6,'CANCELLED')`, org, team, session, local(10, 16, 0), local(10, 17, 0), owner); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO training_feedback(organization_id,training_id,attendance,actual_duration,rpe,objective_achieved,created_by,created_at)
		 VALUES($1,$2,10,60,5,true,$3,$4)`, org, session, owner, time.Date(2026, 4, 2, 18, 0, 0, 0, jakarta)); err != nil {
			return err
		}
		// One committed curriculum and one unreviewed draft over the same dates.
		active, draft := uuid.NewString(), uuid.NewString()
		if _, err := tx.Exec(ctx, `INSERT INTO curricula(id,organization_id,team_id,title,start_date,end_date,status) VALUES
		 ($1,$3,$4,'Spring','2026-03-01','2026-03-31','ACTIVE'),($2,$3,$4,'Draft idea','2026-03-01','2026-03-31','DRAFT')`,
			active, draft, org, team); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO curriculum_blocks(organization_id,curriculum_id,sequence,title,start_date,end_date,technical_focus,physical_focus)
		 VALUES($1,$2,1,'Spring block','2026-03-01','2026-03-31','First touch',''),($1,$3,1,'Draft block','2026-03-01','2026-03-31','','Sprint work')`,
			org, active, draft)
		return err
	})

	h := router(New(config.Config{}, st, nil))
	ownerP := fixture{}.principal(owner, org, "OWNER")
	code, body := call(t, h, ownerP, "GET", "/analytics/team?team_id="+team+"&from=2026-03-01&to=2026-03-31", nil)
	if code != 200 {
		t.Fatalf("team analytics: %d %v", code, body)
	}
	matches := dig(t, body, "matches").([]any)
	if len(matches) != 2 || dig(t, matches[0], "opponent") != "first-midnight" || dig(t, matches[1], "opponent") != "last-late" ||
		dig(t, matches[1], "date") != "2026-03-31" {
		t.Fatalf("inclusive local-date window: %v", matches)
	}
	if num(t, body, "training", "sessions") != 0 {
		t.Fatalf("a session whose only event was cancelled is dated by its feedback (April): %v", dig(t, body, "training"))
	}
	focus := dig(t, body, "development_focus")
	if num(t, focus, "n") != 1 || num(t, focus, "curricula") != 1 || num(t, focus, "domains", 2, "overlap_days") != 0 {
		t.Fatalf("draft curricula must not count as the team's development focus: %v", focus)
	}

	code, body = call(t, h, ownerP, "GET", "/analytics/team?team_id="+team+"&from=2026-04-01&to=2026-04-30", nil)
	if code != 200 || num(t, body, "training", "sessions") != 1 || dig(t, body, "training", "balance", "recent_sessions", 0, "date_basis") != "FEEDBACK" {
		t.Fatalf("feedback-dated session: %d %v", code, dig(t, body, "training"))
	}

	// A coach assigned to one team cannot read a player of another team in the same organization.
	coachP := fixture{}.principal(coach, org, "HEAD_COACH")
	if code, body := call(t, h, coachP, "GET", "/analytics/players/"+playerOther, nil); code != 403 {
		t.Fatalf("cross-team player: %d %v", code, body)
	}
	if code, body := call(t, h, coachP, "GET", "/analytics/players?team_id="+other, nil); code != 403 {
		t.Fatalf("cross-team squad: %d %v", code, body)
	}
}
