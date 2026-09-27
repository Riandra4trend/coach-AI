package analytics

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/auth"
)

// queryFunc runs fn in a tenant transaction after the active team has been authorized; in the
// chat it is ai.ToolScope.Query.
type queryFunc func(ctx context.Context, fn func(tx pgx.Tx) error) error

func object(properties map[string]*genai.Schema, required ...string) *genai.Schema {
	return &genai.Schema{Type: genai.TypeObject, Properties: properties, Required: required}
}

// Tools are the read-only chat tools this module contributes. Each reads the active team only;
// the model chooses the window, never the team or the organization.
func (s *Service) Tools() []ai.Tool {
	return []ai.Tool{
		{
			Name: "get_team_performance_trend",
			Description: "The active team's completed-match record, per-match averages with sample sizes, and the trend " +
				"of the most recent completed matches against the same number before them. Use it before judging form.",
			Parameters: object(map[string]*genai.Schema{
				"days": ai.IntegerSchema("Window in days ending today, 1 to 400. Default 90."),
			}),
			Run: func(ctx context.Context, scope ai.ToolScope, args map[string]any) (map[string]any, error) {
				return s.performanceTrend(ctx, scope.Principal, scope.TeamID, scope.Query, args)
			},
		},
		{
			Name: "get_attendance_summary",
			Description: "Training attendance for the active team: players present per session from coach feedback " +
				"against the active squad, and per-player attendance where it was recorded.",
			Parameters: object(map[string]*genai.Schema{
				"days": ai.IntegerSchema("Window in days ending today, 1 to 400. Default 30."),
			}),
			Run: func(ctx context.Context, scope ai.ToolScope, args map[string]any) (map[string]any, error) {
				return s.attendanceSummary(ctx, scope.Principal, scope.TeamID, scope.Query, args)
			},
		},
		{
			Name: "get_training_load_trend",
			Description: "Weekly session-RPE training load (RPE x actual minutes from coach feedback) for the active team, " +
				"with the planned load mix. Use it before recommending intensity.",
			Parameters: object(map[string]*genai.Schema{
				"weeks": ai.IntegerSchema("How many weeks ending this week, 1 to 52. Default 8."),
			}),
			Run: func(ctx context.Context, scope ai.ToolScope, args map[string]any) (map[string]any, error) {
				return s.loadTrend(ctx, scope.Principal, scope.TeamID, scope.Query, args)
			},
		},
		{
			Name: "get_training_balance",
			Description: "How the active team's approved, scheduled and completed sessions spread across themes such as " +
				"build-up, finishing, 1v1, defending, transition and set pieces, with the themes of the latest sessions.",
			Parameters: object(map[string]*genai.Schema{
				"days": ai.IntegerSchema("Window in days ending today, 1 to 400. Default 30."),
			}),
			Run: func(ctx context.Context, scope ai.ToolScope, args map[string]any) (map[string]any, error) {
				return s.trainingBalance(ctx, scope.Principal, scope.TeamID, scope.Query, args)
			},
		},
		{
			Name: "get_player_trend",
			Description: "One player's match-by-match statistics, training attendance, assessments and development goals. " +
				"Identify the player by name, part of a name, or shirt number; if several match, the candidates are returned.",
			Parameters: object(map[string]*genai.Schema{
				"player": {Type: genai.TypeString, Description: "Player name, part of the name, or shirt number."},
				"days":   ai.IntegerSchema("Window in days ending today, 1 to 400. Default 180."),
			}, "player"),
			Run: func(ctx context.Context, scope ai.ToolScope, args map[string]any) (map[string]any, error) {
				return s.playerTrend(ctx, scope.Principal, scope.TeamID, scope.Query, args)
			},
		},
	}
}

// teamOverDays computes the team analytics for the last `days` days in the organization's timezone.
func (s *Service) teamOverDays(ctx context.Context, p auth.Principal, teamID string, query queryFunc, days int) (TeamAnalytics, error) {
	var out TeamAnalytics
	err := query(ctx, func(tx pgx.Tx) error {
		team, err := loadTeam(ctx, tx, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		now := s.now()
		data, err := loadTeamData(ctx, tx, p.OrganizationID, team, lastDays(days, now, team.location), now)
		if err != nil {
			return err
		}
		out = computeTeam(data)
		return nil
	})
	return out, err
}

func windowSummary(w Window) map[string]any {
	return map[string]any{"from": w.From, "to": w.To, "days": w.Days, "timezone": w.Timezone}
}

func (s *Service) performanceTrend(ctx context.Context, p auth.Principal, teamID string, query queryFunc, args map[string]any) (map[string]any, error) {
	t, err := s.teamOverDays(ctx, p, teamID, query, ai.IntArg(args, "days", defaultWindowDays, maxWindowDays))
	if err != nil {
		return nil, err
	}
	recent := make([]map[string]any, 0, 10)
	for index := len(t.Matches) - 1; index >= 0 && len(recent) < 10; index-- {
		m := t.Matches[index]
		recent = append(recent, map[string]any{
			"date": m.Date, "opponent": m.Opponent, "competition": m.Competition, "score": fmt.Sprintf("%d-%d", m.ScoreFor, m.ScoreAgainst),
			"result": m.Result, "possession": m.Possession, "pass_completion": m.PassCompletion, "shots": m.Shots,
			"shots_on_target": m.ShotsOnTarget, "xg": m.XG, "turnovers": m.Turnovers, "final_third_entries": m.FinalThirdEntries,
		})
	}
	result := map[string]any{"window": windowSummary(t.Window), "record": t.Record, "averages": t.Averages,
		"trend": t.Trend, "recent_matches": recent}
	if t.Record.Played == 0 {
		result["note"] = "No completed matches with recorded scores in this window. Say so; do not estimate form."
	}
	return result, nil
}

func (s *Service) attendanceSummary(ctx context.Context, p auth.Principal, teamID string, query queryFunc, args map[string]any) (map[string]any, error) {
	t, err := s.teamOverDays(ctx, p, teamID, query, ai.IntArg(args, "days", 30, maxWindowDays))
	if err != nil {
		return nil, err
	}
	a := t.Training.Attendance
	players := make([]map[string]any, 0, len(a.Players))
	for _, item := range a.Players {
		if item.Recorded == 0 {
			continue
		}
		players = append(players, map[string]any{
			"name": strings.TrimSpace(item.Player.FirstName + " " + item.Player.LastName), "shirt_number": item.Player.ShirtNumber,
			"recorded_sessions": item.Recorded, "present": item.Present, "late": item.Late, "excused": item.Excused,
			"absent": item.Absent, "attendance_pct": item.Rate.Value,
		})
		if len(players) == 60 {
			break
		}
	}
	result := map[string]any{
		"window": windowSummary(t.Window), "active_squad_size": a.SquadSize, "sessions_with_feedback": t.Training.FeedbackSessions,
		"average_players_present": a.AveragePresent, "average_attendance_pct_of_squad": a.Rate,
		"sessions_with_player_attendance": a.RecordedSessions, "players": players,
		"method": "Squad attendance compares players present in session feedback with today's active squad. " +
			"Per-player attendance counts PRESENT and LATE as attended.",
	}
	if t.Training.FeedbackSessions == 0 && a.RecordedSessions == 0 {
		result["note"] = "No attendance was recorded in this window. Say so rather than estimating."
	}
	return result, nil
}

func (s *Service) loadTrend(ctx context.Context, p auth.Principal, teamID string, query queryFunc, args map[string]any) (map[string]any, error) {
	weeks := ai.IntArg(args, "weeks", 8, 52)
	var out TeamAnalytics
	err := query(ctx, func(tx pgx.Tx) error {
		team, err := loadTeam(ctx, tx, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		now := s.now()
		// Whole ISO weeks: from the Monday `weeks-1` weeks before this week's Monday through today.
		_, monday := isoWeek(now, team.location)
		from := time.Date(monday.Year(), monday.Month(), monday.Day()-7*(weeks-1), 0, 0, 0, 0, team.location)
		window := newWindow(from, localDay(now, team.location), team.location)
		data, err := loadTeamData(ctx, tx, p.OrganizationID, team, window, now)
		if err != nil {
			return err
		}
		out = computeTeam(data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	tr := out.Training
	result := map[string]any{
		"window": windowSummary(out.Window), "weeks": tr.WeeklyLoad, "weekly_srpe_average": tr.WeeklyLoadAverage,
		"average_rpe": tr.AverageRPE, "planned_load_mix": tr.LoadDistribution, "delivered_sessions": tr.DeliveredSessions,
		"past_sessions_without_feedback": tr.FeedbackMissing,
		"method": "Session-RPE load = RPE x actual minutes from each session's latest feedback, grouped by ISO week " +
			"in the organization's timezone. A null week had no feedback, which is not the same as no training.",
	}
	if tr.FeedbackSessions == 0 {
		result["note"] = "No session feedback in this period, so training load cannot be measured. Say so."
	}
	return result, nil
}

func (s *Service) trainingBalance(ctx context.Context, p auth.Principal, teamID string, query queryFunc, args map[string]any) (map[string]any, error) {
	t, err := s.teamOverDays(ctx, p, teamID, query, ai.IntArg(args, "days", 30, maxWindowDays))
	if err != nil {
		return nil, err
	}
	b := t.Training.Balance
	result := map[string]any{
		"window": windowSummary(t.Window), "programme_sessions": b.N, "classified": b.Classified,
		"unclassified": b.Unclassified, "themes": b.Themes, "recent_sessions": b.Recent,
		"method": "Keyword match (English and Indonesian) over session title and primary objective. A session can " +
			"count toward several themes; share_pct splits each session equally between its themes.",
	}
	if b.N == 0 {
		result["note"] = "No approved, scheduled or completed sessions in this window. Say so rather than guessing the balance."
	}
	return result, nil
}

// matchPlayers finds squad members by shirt number or case-insensitive name fragment. An exact
// full-name match wins over partial matches so "Dimas" does not become ambiguous with "Dimas Putra"
// when the coach typed the full name.
func matchPlayers(players []playerRef, term string) []playerRef {
	term = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(term), "#"))
	if term == "" {
		return nil
	}
	if number, err := strconv.Atoi(term); err == nil {
		found := make([]playerRef, 0, 1)
		for _, player := range players {
			if player.ShirtNumber != nil && *player.ShirtNumber == number {
				found = append(found, player)
			}
		}
		return found
	}
	needle := strings.Join(strings.Fields(strings.ToLower(term)), " ")
	var exact, partial []playerRef
	for _, player := range players {
		name := strings.Join(strings.Fields(strings.ToLower(player.FirstName+" "+player.LastName)), " ")
		switch {
		case name == needle:
			exact = append(exact, player)
		case strings.Contains(name, needle):
			partial = append(partial, player)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return partial
}

func playerName(p playerRef) string { return strings.TrimSpace(p.FirstName + " " + p.LastName) }

func (s *Service) playerTrend(ctx context.Context, p auth.Principal, teamID string, query queryFunc, args map[string]any) (map[string]any, error) {
	var term string
	switch value := args["player"].(type) {
	case string:
		term = value
	case float64:
		term = strconv.Itoa(int(value))
	}
	if strings.TrimSpace(term) == "" || len(term) > 100 {
		return nil, fmt.Errorf("provide the player's name, part of it, or shirt number")
	}
	days := ai.IntArg(args, "days", 180, maxWindowDays)
	// The detail queries read the principal from the context; set it explicitly rather than
	// relying on the caller's context carrying it.
	ctx = auth.WithPrincipal(ctx, p)
	result := map[string]any{}
	err := query(ctx, func(tx pgx.Tx) error {
		team, err := loadTeam(ctx, tx, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		squad, err := loadPlayers(ctx, tx, p.OrganizationID, teamID)
		if err != nil {
			return err
		}
		found := matchPlayers(squad, term)
		switch {
		case len(found) == 0:
			result = map[string]any{"found": false,
				"note": "No player in this team matches that name or number. Ask the coach to check it."}
			return nil
		case len(found) > 1:
			candidates := make([]map[string]any, 0, len(found))
			for _, player := range found {
				candidates = append(candidates, map[string]any{"name": playerName(player), "shirt_number": player.ShirtNumber, "position": player.Position})
			}
			result = map[string]any{"found": false, "ambiguous": true, "candidates": candidates,
				"note": "Several players match. Ask the coach which one they mean."}
			return nil
		}
		now := s.now()
		detail, err := playerDetailFor(ctx, tx, p, playerProfile{playerRef: found[0], TeamID: teamID}, team.location,
			lastDays(days, now, team.location), now)
		if err != nil {
			return err
		}
		matches := detail.Matches
		if len(matches) > 10 {
			matches = matches[len(matches)-10:]
		}
		assessments := detail.Assessments
		if len(assessments) > 5 {
			assessments = assessments[:5]
		}
		result = map[string]any{
			"found": true,
			"player": map[string]any{"name": playerName(found[0]), "shirt_number": found[0].ShirtNumber,
				"position": found[0].Position, "status": found[0].Status},
			"window": windowSummary(detail.Window), "match_summary": detail.Summary, "recent_matches": matches,
			"training_attendance": detail.TrainingAttendance, "assessments": assessments,
			"development_goals": detail.DevelopmentGoals, "observations": detail.Observations,
			"guidance": "Describe what the records show and name current development areas. Never give the player a permanent or negative label.",
		}
		return nil
	})
	return result, err
}
