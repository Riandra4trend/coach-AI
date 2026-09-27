package curriculum

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// A finished curriculum is read-only, so a session that never reached the calendar must not stay
// locked to it: linking the session elsewhere releases the old link. Scheduled and delivered
// sessions remain its history.
func TestIntegrationFinishedCurriculumReleasesUndeliveredSessions(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head := f.as(t, svc, "HEAD_COACH")
	var old, next Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &old)
	reusable := f.training(t, f.team, "Reusable rondo", "LOW", "APPROVED")
	delivered := f.training(t, f.team, "Delivered rondo", "LOW", "APPROVED")
	onCalendar := f.training(t, f.team, "Scheduled rondo", "LOW", "APPROVED")
	for _, id := range []string{reusable, delivered, onCalendar} {
		head.do("POST", "/curricula/"+old.ID+"/blocks/"+old.Blocks[0].ID+"/sessions", map[string]any{"training_id": id}, 201, nil)
	}
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE training_sessions SET status=CASE WHEN id=$2 THEN 'COMPLETED' ELSE 'SCHEDULED' END
		 WHERE organization_id=$1 AND id IN ($2,$3)`, f.org, delivered, onCalendar)
		return err
	})
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &next)
	nextBlock := "/curricula/" + next.ID + "/blocks/" + next.Blocks[0].ID + "/sessions"

	// While the old plan is still open, the session must be unlinked there first.
	expectError(t, head.do("POST", nextBlock, map[string]any{"training_id": reusable}, 409, nil), "Unlink it there first")

	head.do("POST", "/curricula/"+old.ID+"/archive", map[string]any{"version": 1, "confirmed": true}, 200, nil)
	head.do("DELETE", "/curricula/"+old.ID+"/blocks/"+old.Blocks[0].ID+"/sessions/"+reusable, nil, 409, nil)
	var linked LinkedSession
	head.do("POST", nextBlock, map[string]any{"training_id": reusable}, 201, &linked)
	if linked.ID != reusable || linked.BlockID != next.Blocks[0].ID {
		t.Fatalf("the released session should now belong to the new curriculum: %+v", linked)
	}
	expectError(t, head.do("POST", nextBlock, map[string]any{"training_id": delivered}, 409, nil), "stays in its history")
	expectError(t, head.do("POST", nextBlock, map[string]any{"training_id": onCalendar}, 409, nil), "Cancel its calendar event")

	var archived Detail
	head.do("GET", "/curricula/"+old.ID, nil, 200, &archived)
	kept := map[string]bool{}
	for _, session := range archived.Blocks[0].Sessions {
		kept[session.ID] = true
	}
	if len(kept) != 2 || !kept[delivered] || !kept[onCalendar] {
		t.Fatalf("the archived curriculum keeps what it put on the calendar: %+v", archived.Blocks[0].Sessions)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_logs WHERE organization_id=$1 AND action='curriculum.session_released' AND resource_id=$2`, f.org, old.ID); n != 1 {
		t.Fatalf("releasing a session from a finished curriculum is audited, got %d", n)
	}
}

// When every proposed time clashes, the coach can still move sessions in the preview and
// confirm them; the preview must not claim that nothing is schedulable.
func TestIntegrationPreviewWithOnlyConflictsCanBeConfirmed(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head := f.as(t, svc, "HEAD_COACH")
	var c Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &c)
	path := "/curricula/" + c.ID
	session := f.training(t, f.team, "Half-turn receiving", "MEDIUM", "APPROVED")
	head.do("POST", path+"/blocks/"+c.Blocks[0].ID+"/sessions", map[string]any{"training_id": session}, 201, nil)
	head.do("POST", path+"/approve", map[string]any{"version": 1}, 200, nil)
	f.exec(t, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO calendar_events(id,organization_id,team_id,title,event_type,starts_at,ends_at,timezone,created_by)
		 VALUES(gen_random_uuid(),$1,$2,'Team meeting','TEAM_MEETING',$3,$4,'Asia/Jakarta',$5)`, f.org, f.team,
			time.Date(2026, 10, 6, 17, 0, 0, 0, jakarta), time.Date(2026, 10, 6, 18, 0, 0, 0, jakarta), f.users["OWNER"])
		return err
	})
	var preview Preview
	head.do("POST", path+"/schedule/preview", map[string]any{"start_time": "17:30"}, 200, &preview)
	if len(preview.Slots) != 1 || preview.Slots[0].Status != "CONFLICT" {
		t.Fatalf("the only slot should clash with the team meeting: %+v", preview.Slots)
	}
	if !preview.CanConfirm || !strings.Contains(preview.Notice, "overlaps an existing booking") {
		t.Fatalf("a clashing approved session is still schedulable once moved: can_confirm=%v notice=%q", preview.CanConfirm, preview.Notice)
	}
	head.do("POST", path+"/schedule", map[string]any{"version": 2, "slots": []map[string]any{{
		"training_id": session, "starts_at": "2026-10-06T18:30:00+07:00", "ends_at": "2026-10-06T19:45:00+07:00"}}}, 201, nil)
}

func TestIntegrationPatchRejectsAnotherCurriculumsBlock(t *testing.T) {
	f := newFixture(t, openStore(t))
	svc := newService(t, f, nil, 100)
	head := f.as(t, svc, "HEAD_COACH")
	var mine, other Detail
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &mine)
	head.do("POST", "/curricula", threeWeeks(f.team), 201, &other)
	blocks := asInputs(mine.Blocks)
	blocks[0]["id"] = other.Blocks[0].ID
	expectError(t, head.do("PATCH", "/curricula/"+mine.ID, map[string]any{"version": 1, "blocks": blocks}, 400, nil), "not part of this curriculum")
	var untouched Detail
	head.do("GET", "/curricula/"+other.ID, nil, 200, &untouched)
	if untouched.Version != 1 || untouched.Blocks[0].Title != other.Blocks[0].Title {
		t.Fatalf("another curriculum's block must not change: %+v", untouched.Blocks[0])
	}
}
