package matches

import (
	"context"
	"testing"

	"github.com/football-coach-ai/api/internal/auth"
)

// TestReviewRegressions covers defects found in the independent review, plus the cross-team and
// cross-tenant paths for the nested resources (events, sheets, reviews, observations).
func TestReviewRegressions(t *testing.T) {
	w := setup(t)
	played := w.createMatch(w.coach, map[string]any{"team_id": w.teamA1, "opponent": "Regression FC", "starts_at": kickoff(3),
		"status": "COMPLETED", "score_for": 2, "score_against": 0})
	path := "/matches/" + played.ID
	w.expect(w.call(w.coach, "PUT", path+"/player-stats", map[string]any{"stats_version": 0, "items": []map[string]any{
		{"player_id": w.players[0], "minutes": 90, "goals": 1, "passes": 40, "passes_completed": 30},
		{"player_id": w.players[1], "minutes": 60, "passes": 20},
	}}), 200, "")

	// Omitting items must not read as "clear the sheet"; only an explicit empty list does.
	w.expect(w.call(w.coach, "PUT", path+"/player-stats", map[string]any{"stats_version": 1}), 400, "Include items")
	w.expect(w.call(w.coach, "PUT", path+"/player-stats", `{"stats_version":1,"items":null}`), 400, "Include items")
	r := w.call(w.manager, "GET", path, nil)
	var detail matchDetail
	r.decode(t, &detail)
	if detail.StatsVersion != 1 || len(detail.PlayerStats) != 2 {
		t.Fatalf("the sheet survives a PUT without items: %+v", detail.PlayerStats)
	}

	// Pass completion counts only lines where completed passes were recorded: "not recorded" is not zero.
	// Adi completes 30 of 40 in one match; in another only his 20 attempts are known, so 75%, not 50%.
	second := w.createMatch(w.coach, map[string]any{"team_id": w.teamA1, "opponent": "Second FC", "starts_at": kickoff(5),
		"status": "COMPLETED", "score_for": 0, "score_against": 0})
	w.expect(w.call(w.coach, "PUT", "/matches/"+second.ID+"/player-stats", map[string]any{"stats_version": 0, "items": []map[string]any{
		{"player_id": w.players[0], "minutes": 90, "passes": 20},
	}}), 200, "")
	ctx := auth.WithPrincipal(context.Background(), w.coach)
	stats, err := w.svc.toolPlayerStats(ctx, w.querier(w.coach, w.teamA1), w.teamA1, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, row := range stats["players"].([]map[string]any) {
		if row["player"] == "Adi Test" {
			checked++
			if row["pass_completion_pct"] != 75.0 || row["passes"] != int32(60) {
				t.Fatalf("pass completion over lines with both counts: %v", row)
			}
		}
		if row["player"] == "Budi Test" && row["pass_completion_pct"] != nil {
			t.Fatalf("pass completion without completed passes must be null, not 0: %v", row)
		}
	}
	if checked != 1 {
		t.Fatalf("expected Adi's totals: %v", stats["players"])
	}

	// Events start at kick-off: a fixture weeks away cannot collect tags that would later feed its review.
	later := w.createMatch(w.coach, map[string]any{"team_id": w.teamA1, "opponent": "Later FC", "starts_at": kickoff(-30)})
	w.expect(w.call(w.coach, "POST", "/matches/"+later.ID+"/events", map[string]any{"minute": 5, "event_type": "GOAL"}), 409, "not kicked off")
	live := w.createMatch(w.coach, map[string]any{"team_id": w.teamA1, "opponent": "Live FC", "starts_at": kickoff(0)})
	w.expect(w.call(w.coach, "POST", "/matches/"+live.ID+"/events", map[string]any{"minute": 5, "event_type": "GOAL"}), 201, "")

	// Nested resources of another team are refused, and another organization sees nothing.
	other := w.createMatch(w.owner, map[string]any{"team_id": w.teamA2, "opponent": "Other team", "starts_at": kickoff(2),
		"status": "COMPLETED", "score_for": 0, "score_against": 0})
	r = w.call(w.owner, "POST", "/matches/"+other.ID+"/events", map[string]any{"minute": 5, "event_type": "GOAL_CONCEDED"})
	w.expect(r, 201, "")
	var event Event
	r.decode(t, &event)
	w.expect(w.call(w.coach, "DELETE", path+"/events/"+event.ID, nil), 404, "")
	w.expect(w.call(w.coach, "DELETE", "/matches/"+other.ID+"/events/"+event.ID, nil), 403, "")
	w.expect(w.call(w.coach, "GET", "/matches/"+other.ID+"/reviews", nil), 403, "")
	w.expect(w.call(w.coach, "GET", "/matches/"+other.ID+"/event-summary", nil), 403, "")
	w.expect(w.call(w.coach, "PUT", "/matches/"+other.ID+"/player-stats", map[string]any{"stats_version": 0, "items": []any{}}), 403, "")
	w.expect(w.call(w.coach, "DELETE", "/matches/"+other.ID, map[string]any{"version": 1}), 403, "")
	w.expect(w.call(w.ownerB, "DELETE", "/matches/"+other.ID+"/events/"+event.ID, nil), 404, "")
	w.expect(w.call(w.ownerB, "GET", "/matches/"+other.ID+"/reviews", nil), 404, "")
	w.expect(w.call(w.ownerB, "PUT", "/matches/"+other.ID+"/player-stats", map[string]any{"stats_version": 0, "items": []any{}}), 404, "")
	r = w.call(w.owner, "POST", "/observations", map[string]any{"team_id": w.teamA2, "category": "GENERAL", "observation": "Owner note on the U14."})
	w.expect(r, 201, "")
	var observation Observation
	r.decode(t, &observation)
	// The head coach has team:write, but only for the team they are assigned to.
	w.expect(w.call(w.coach, "DELETE", "/observations/"+observation.ID, nil), 403, "access to this team")
	w.expect(w.call(w.coach, "GET", "/observations?team_id="+w.teamA1+"&match_id="+other.ID, nil), 200, "")
}
