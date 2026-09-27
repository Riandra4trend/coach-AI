package matches

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/auth"
)

// querier runs fn in a tenant transaction after the active team's access check. In the chat it
// is ToolScope.Query; tests supply their own.
type querier func(ctx context.Context, fn func(tx pgx.Tx) error) error

func stringArg(args map[string]any, key string) string {
	value, _ := args[key].(string)
	return strings.TrimSpace(value)
}

// likePattern matches a coach-typed fragment literally, so "%" or "_" are not wildcards.
func likePattern(fragment string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(fragment) + "%"
}

func (s *Service) tools() []ai.Tool {
	bind := func(run func(ctx context.Context, query querier, teamID string, args map[string]any) (map[string]any, error)) func(context.Context, ai.ToolScope, map[string]any) (map[string]any, error) {
		return func(ctx context.Context, scope ai.ToolScope, args map[string]any) (map[string]any, error) {
			// The helpers read the principal from the context; the scope is the only authority.
			ctx = auth.WithPrincipal(ctx, scope.Principal)
			return run(ctx, scope.Query, scope.TeamID, args)
		}
	}
	return []ai.Tool{
		{
			Name: "get_match_detail",
			Description: "One recorded match for the active team: score, team statistics, player statistics, tagged events counted by type and pitch zone, and coach observations linked to it. " +
				"Without arguments it returns the most recent completed match; pass an opponent name fragment or a date to pick another.",
			Parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"opponent": {Type: genai.TypeString, Description: "Part of the opponent's name, for example \"Persib\"."},
				"date":     {Type: genai.TypeString, Description: "Match date as YYYY-MM-DD in the academy's time zone."},
			}},
			Run: bind(s.toolMatchDetail),
		},
		{
			Name: "get_match_event_summary",
			Description: "Tagged match events over the team's last completed matches, counted by event type and by pitch zone (a 3x3 grid relative to our own goal). " +
				"Use it for questions such as where the team loses the ball (TURNOVER), where chances are conceded, or where the press wins the ball back.",
			Parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"matches":    ai.IntegerSchema("How many recent completed matches to include, 1 to 10. Default 5."),
				"event_type": {Type: genai.TypeString, Description: "Optional single event type to focus on.", Enum: EventTypes},
			}},
			Run: bind(s.toolEventSummary),
		},
		{
			Name: "get_player_match_stats",
			Description: "Per-player totals over the team's last completed matches: appearances, starts, minutes, goals, assists, shots, passing, dribbles, duels, recoveries, interceptions, tackles and turnovers. " +
				"Values that were never recorded are null, not zero.",
			Parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"matches": ai.IntegerSchema("How many recent completed matches to include, 1 to 10. Default 5."),
				"player":  {Type: genai.TypeString, Description: "Optional part of a player's name to return only matching players."},
			}},
			Run: bind(s.toolPlayerStats),
		},
	}
}

func (s *Service) toolMatchDetail(ctx context.Context, query querier, teamID string, args map[string]any) (map[string]any, error) {
	p := auth.Current(ctx)
	opponent := text(stringArg(args, "opponent"), 80)
	date := stringArg(args, "date")
	if date != "" {
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil, fmt.Errorf("date must be formatted YYYY-MM-DD")
		}
	}
	result := map[string]any{}
	err := query(ctx, func(tx pgx.Tx) error {
		location, err := organizationLocation(ctx, tx, p.OrganizationID)
		if err != nil {
			return err
		}
		pattern := ""
		if opponent != "" {
			pattern = likePattern(opponent)
		}
		// Without a filter only completed matches have anything to analyse; with one, a coach may
		// ask about any fixture, but a completed match is still preferred.
		match, err := scanMatch(tx.QueryRow(ctx, `SELECT `+matchColumns+` FROM matches m
		 WHERE m.organization_id=$1 AND m.team_id=$2
		  AND ($3='' OR m.opponent ILIKE $3 ESCAPE '\')
		  AND ($4='' OR (m.starts_at AT TIME ZONE $5)::date=NULLIF($4,'')::date)
		  AND ($3<>'' OR $4<>'' OR m.status='COMPLETED')
		 ORDER BY (m.status='COMPLETED') DESC,m.starts_at DESC,m.id LIMIT 1`,
			p.OrganizationID, teamID, pattern, date, location.String()))
		if errors.Is(err, pgx.ErrNoRows) {
			result["match"] = nil
			result["note"] = "No recorded match for this team matches that request. Say so instead of describing a match."
			return nil
		}
		if err != nil {
			return err
		}
		line := matchLine(match, location)
		line["status"] = match.Status
		if match.Notes != "" {
			line["coach_notes"] = match.Notes
		}
		result["match"] = line
		players, err := loadPlayerStats(ctx, tx, match.ID)
		if err != nil {
			return err
		}
		lines := make([]map[string]any, 0, len(players))
		for _, player := range players {
			lines = append(lines, playerLine(player))
		}
		result["player_stats"] = lines
		events, err := loadEvents(ctx, tx, match.ID)
		if err != nil {
			return err
		}
		block := eventBlock(summarise(match.ID, events))
		block["zone_grid"] = "3x3 relative to our own goal: DEF = our defensive third, ATT = the opponent's third."
		result["events"] = block
		observations, err := queryObservations(ctx, tx, observationFilter{TeamID: teamID, MatchID: match.ID, Limit: 20})
		if err != nil {
			return err
		}
		notes := make([]map[string]any, 0, len(observations))
		for _, item := range observations {
			notes = append(notes, observationLine(item, location, true))
		}
		result["coach_observations"] = notes
		if gaps := recordGaps(match, players, events, observations); len(gaps) > 0 {
			result["not_recorded"] = gapTexts(gaps, "en")
		}
		return nil
	})
	return result, err
}

type recentMatch struct {
	id       string
	startsAt time.Time
	opponent string
	scored   *int
	conceded *int
}

func recentCompleted(ctx context.Context, tx pgx.Tx, teamID string, limit int) ([]recentMatch, error) {
	p := auth.Current(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,starts_at,opponent,score_for,score_against FROM matches
	 WHERE organization_id=$1 AND team_id=$2 AND status='COMPLETED' ORDER BY starts_at DESC,id LIMIT $3`, p.OrganizationID, teamID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]recentMatch, 0)
	for rows.Next() {
		var item recentMatch
		if err := rows.Scan(&item.id, &item.startsAt, &item.opponent, &item.scored, &item.conceded); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (item recentMatch) describe(location *time.Location) map[string]any {
	line := map[string]any{"date": item.startsAt.In(location).Format("2006-01-02"), "opponent": item.opponent}
	if item.scored != nil && item.conceded != nil {
		line["score"] = fmt.Sprintf("%d-%d", *item.scored, *item.conceded)
	}
	return line
}

func (s *Service) toolEventSummary(ctx context.Context, query querier, teamID string, args map[string]any) (map[string]any, error) {
	p := auth.Current(ctx)
	limit := ai.IntArg(args, "matches", 5, 10)
	eventType := strings.ToUpper(stringArg(args, "event_type"))
	if eventType != "" && !member(EventTypes, eventType) {
		return nil, fmt.Errorf("event_type must be one of %s", strings.Join(EventTypes, ", "))
	}
	result := map[string]any{}
	err := query(ctx, func(tx pgx.Tx) error {
		location, err := organizationLocation(ctx, tx, p.OrganizationID)
		if err != nil {
			return err
		}
		recent, err := recentCompleted(ctx, tx, teamID, limit)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(recent))
		for _, item := range recent {
			ids = append(ids, item.id)
		}
		counts := map[string]int{}
		rows, err := tx.Query(ctx, `SELECT match_id::text,count(*)::int FROM match_events WHERE organization_id=$1
		 AND match_id=ANY($2::uuid[]) AND ($3='' OR event_type=$3) GROUP BY match_id`, p.OrganizationID, ids, eventType)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var count int
			if err := rows.Scan(&id, &count); err != nil {
				rows.Close()
				return err
			}
			counts[id] = count
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		considered := make([]map[string]any, 0, len(recent))
		tagged := 0
		for _, item := range recent {
			line := item.describe(location)
			line["events"] = counts[item.id]
			if counts[item.id] > 0 {
				tagged++
			}
			considered = append(considered, line)
		}
		tags, err := eventTags(ctx, tx, ids)
		if err != nil {
			return err
		}
		if eventType != "" {
			filtered := tags[:0]
			for _, tag := range tags {
				if tag.eventType == eventType {
					filtered = append(filtered, tag)
				}
			}
			tags = filtered
		}
		summary := summariseTags(tags)
		block := eventBlock(summary)
		cells := summary.Cells
		if len(cells) > 30 {
			cells = cells[:30]
		}
		block["by_type_and_zone"] = cells
		block["by_zone"] = summary.ByZone
		result["matches_considered"] = considered
		result["matches_with_tagged_events"] = tagged
		result["events"] = block
		result["zone_grid"] = "3x3 relative to our own goal: DEF = our defensive third, MID = middle third, ATT = the opponent's third; LEFT/RIGHT as our players attack."
		if eventType != "" {
			result["event_type"] = eventType
		}
		switch {
		case len(recent) == 0:
			result["note"] = "No completed matches are recorded for this team."
		case summary.Total == 0:
			result["note"] = "No events were tagged in these matches, so zone patterns cannot be read from stored data."
		}
		return nil
	})
	return result, err
}

func (s *Service) toolPlayerStats(ctx context.Context, query querier, teamID string, args map[string]any) (map[string]any, error) {
	p := auth.Current(ctx)
	limit := ai.IntArg(args, "matches", 5, 10)
	player := text(stringArg(args, "player"), 80)
	pattern := ""
	if player != "" {
		pattern = likePattern(player)
	}
	result := map[string]any{}
	err := query(ctx, func(tx pgx.Tx) error {
		location, err := organizationLocation(ctx, tx, p.OrganizationID)
		if err != nil {
			return err
		}
		recent, err := recentCompleted(ctx, tx, teamID, limit)
		if err != nil {
			return err
		}
		ids := make([]string, 0, len(recent))
		considered := make([]map[string]any, 0, len(recent))
		for _, item := range recent {
			ids = append(ids, item.id)
			considered = append(considered, item.describe(location))
		}
		var sheets int
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT match_id)::int FROM player_match_stats WHERE organization_id=$1 AND match_id=ANY($2::uuid[])`,
			p.OrganizationID, ids).Scan(&sheets); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT trim(pl.first_name||' '||pl.last_name) AS player,pl.position,
		 count(*)::int AS appearances,(count(*) FILTER (WHERE s.started))::int AS starts,sum(s.minutes)::int AS minutes,
		 sum(s.goals)::int AS goals,sum(s.assists)::int AS assists,sum(s.shots)::int AS shots,sum(s.shots_on_target)::int AS shots_on_target,
		 sum(s.passes)::int AS passes,sum(s.passes_completed)::int AS passes_completed,
		 round(100.0*sum(s.passes_completed)/NULLIF(sum(s.passes) FILTER (WHERE s.passes_completed IS NOT NULL),0),1)::float8 AS pass_completion_pct,
		 sum(s.progressive_passes)::int AS progressive_passes,sum(s.dribbles)::int AS dribbles,
		 sum(s.successful_dribbles)::int AS successful_dribbles,sum(s.duels)::int AS duels,sum(s.duels_won)::int AS duels_won,
		 sum(s.recoveries)::int AS recoveries,sum(s.interceptions)::int AS interceptions,sum(s.tackles)::int AS tackles,
		 sum(s.turnovers)::int AS turnovers
		 FROM player_match_stats s JOIN players pl ON pl.organization_id=s.organization_id AND pl.id=s.player_id
		 WHERE s.organization_id=$1 AND s.match_id=ANY($2::uuid[]) AND pl.team_id=$3
		  AND ($4='' OR (pl.first_name||' '||pl.last_name) ILIKE $4 ESCAPE '\')
		 GROUP BY pl.id,pl.first_name,pl.last_name,pl.position
		 ORDER BY minutes DESC NULLS LAST,player LIMIT 40`, p.OrganizationID, ids, teamID, pattern)
		if err != nil {
			return err
		}
		players, err := ai.Rows(rows)
		if err != nil {
			return err
		}
		result["matches_considered"] = considered
		result["matches_with_player_sheets"] = sheets
		result["players"] = players
		switch {
		case len(recent) == 0:
			result["note"] = "No completed matches are recorded for this team."
		case sheets == 0:
			result["note"] = "No player statistics sheets were recorded for these matches."
		case len(players) == 0 && player != "":
			result["note"] = "No player matching that name has statistics in these matches."
		}
		return nil
	})
	return result, err
}
