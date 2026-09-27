package matches

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

// EventTypes is the fixed tagging vocabulary. "_CONCEDED" and "_AGAINST" types describe the
// opponent's actions; FOUL is a foul our team committed and FOUL_WON one committed against us.
var EventTypes = []string{
	"GOAL", "GOAL_CONCEDED", "SHOT", "SHOT_CONCEDED", "CHANCE_CREATED", "CHANCE_CONCEDED", "TURNOVER", "RECOVERY",
	"PRESS_WIN", "FOUL", "FOUL_WON", "CARD_YELLOW", "CARD_RED", "SUBSTITUTION", "INJURY", "SET_PIECE_FOR",
	"SET_PIECE_AGAINST", "NOTE",
}

// Zones is a 3x3 grid seen from our own goal: DEF is our defensive third, ATT the opponent's,
// LEFT and RIGHT as our players face the opponent's goal.
var Zones = []string{
	"DEF_LEFT", "DEF_CENTRE", "DEF_RIGHT", "MID_LEFT", "MID_CENTRE", "MID_RIGHT", "ATT_LEFT", "ATT_CENTRE", "ATT_RIGHT",
}

var Periods = []string{"FIRST_HALF", "SECOND_HALF", "EXTRA_TIME_FIRST", "EXTRA_TIME_SECOND"}

func member(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// Event is one tagged moment of a match.
type Event struct {
	ID         string    `json:"id"`
	MatchID    string    `json:"match_id"`
	Minute     int       `json:"minute"`
	Period     string    `json:"period"`
	EventType  string    `json:"event_type"`
	Zone       string    `json:"zone"`
	PlayerID   *string   `json:"player_id"`
	PlayerName *string   `json:"player_name"`
	Note       string    `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

const eventColumns = `e.id::text,e.match_id::text,e.minute,e.period,e.event_type,e.zone,e.player_id::text,
 CASE WHEN pl.id IS NULL THEN NULL ELSE trim(pl.first_name||' '||pl.last_name) END,e.note,e.created_at`

func scanEvent(row pgx.Row) (Event, error) {
	var e Event
	err := row.Scan(&e.ID, &e.MatchID, &e.Minute, &e.Period, &e.EventType, &e.Zone, &e.PlayerID, &e.PlayerName, &e.Note, &e.CreatedAt)
	return e, err
}

func loadEvents(ctx context.Context, tx pgx.Tx, matchID string) ([]Event, error) {
	p := auth.Current(ctx)
	rows, err := tx.Query(ctx, `SELECT `+eventColumns+` FROM match_events e
	 LEFT JOIN players pl ON pl.organization_id=e.organization_id AND pl.id=e.player_id
	 WHERE e.organization_id=$1 AND e.match_id=$2 ORDER BY e.minute,e.created_at,e.id LIMIT 1000`, p.OrganizationID, matchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		event, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, event)
	}
	return items, rows.Err()
}

type eventInput struct {
	Minute    *int   `json:"minute"`
	Period    string `json:"period"`
	EventType string `json:"event_type"`
	Zone      string `json:"zone"`
	PlayerID  string `json:"player_id"`
	Note      string `json:"note"`
}

func (in *eventInput) clean() error {
	if in.Minute == nil || *in.Minute < 0 || *in.Minute > 150 {
		return fail(400, "Minute must be between 0 and 150.")
	}
	in.Period = strings.ToUpper(strings.TrimSpace(in.Period))
	if in.Period != "" && !member(Periods, in.Period) {
		return fail(400, "Period must be FIRST_HALF, SECOND_HALF, EXTRA_TIME_FIRST or EXTRA_TIME_SECOND, or empty.")
	}
	in.EventType = strings.ToUpper(strings.TrimSpace(in.EventType))
	if !member(EventTypes, in.EventType) {
		return fail(400, "Event type must be one of: "+strings.Join(EventTypes, ", ")+".")
	}
	in.Zone = strings.ToUpper(strings.TrimSpace(in.Zone))
	if in.Zone != "" && !member(Zones, in.Zone) {
		return fail(400, "Zone must be one of: "+strings.Join(Zones, ", ")+", or empty.")
	}
	if in.PlayerID != "" && !auth.ValidID(in.PlayerID) {
		return fail(400, "player_id must be a valid player identifier.")
	}
	in.Note = strings.TrimSpace(in.Note)
	if tooLong(in.Note, 280) {
		return fail(400, "An event note must be at most 280 characters.")
	}
	return nil
}

const maxEventsPerMatch = 600

func (s *Service) createEvent(w http.ResponseWriter, r *http.Request) {
	var in eventInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := in.clean(); err != nil {
		respond(w, r, err)
		return
	}
	matchID := chi.URLParam(r, "match")
	p := auth.Current(r.Context())
	var event Event
	if s.run(w, r, func(tx pgx.Tx) error {
		// The lock serialises concurrent taggers so the per-match cap holds.
		match, err := s.loadMatch(r.Context(), tx, matchID, true)
		if err != nil {
			return err
		}
		if match.Status == "POSTPONED" || match.Status == "CANCELLED" {
			return fail(409, "This match is "+match.Status+"; events are recorded for matches that are scheduled or completed.")
		}
		// Live tagging starts at kick-off; an event on a fixture weeks away would later feed its review.
		if match.Status == "SCHEDULED" && match.StartsAt.After(s.now().Add(kickOffAllowance)) {
			return fail(409, "This match has not kicked off yet. Tag events from kick-off onwards, or check the kick-off time.")
		}
		if match.EventCount >= maxEventsPerMatch {
			return fail(409, "This match already holds the maximum of 600 events.")
		}
		if in.PlayerID != "" {
			var inTeam bool
			if err := tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM players WHERE organization_id=$1 AND team_id=$2 AND id=$3)`,
				p.OrganizationID, match.TeamID, in.PlayerID).Scan(&inTeam); err != nil {
				return err
			}
			if !inTeam {
				return fail(400, "The player must belong to this match's team.")
			}
		}
		id := store.NewID()
		if _, err := tx.Exec(r.Context(), `INSERT INTO match_events(id,organization_id,match_id,player_id,minute,period,event_type,zone,note,created_by)
		 VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,$9,$10)`, id, p.OrganizationID, matchID, in.PlayerID, *in.Minute,
			in.Period, in.EventType, in.Zone, in.Note, p.UserID); err != nil {
			return err
		}
		event, err = scanEvent(tx.QueryRow(r.Context(), `SELECT `+eventColumns+` FROM match_events e
		 LEFT JOIN players pl ON pl.organization_id=e.organization_id AND pl.id=e.player_id
		 WHERE e.organization_id=$1 AND e.id=$2`, p.OrganizationID, id))
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "match.event_added", "match", matchID, map[string]any{"event_id": id, "event_type": in.EventType})
	}) {
		httpx.JSON(w, 201, event)
	}
}

func (s *Service) deleteEvent(w http.ResponseWriter, r *http.Request) {
	matchID := chi.URLParam(r, "match")
	eventID := chi.URLParam(r, "event")
	if !auth.ValidID(eventID) {
		respond(w, r, fail(400, "Invalid event identifier."))
		return
	}
	p := auth.Current(r.Context())
	if s.run(w, r, func(tx pgx.Tx) error {
		if _, err := s.loadMatch(r.Context(), tx, matchID, false); err != nil {
			return err
		}
		var eventType string
		err := tx.QueryRow(r.Context(), `DELETE FROM match_events WHERE organization_id=$1 AND match_id=$2 AND id=$3 RETURNING event_type`,
			p.OrganizationID, matchID, eventID).Scan(&eventType)
		if err != nil {
			return err
		}
		return audit(r.Context(), tx, "match.event_deleted", "match", matchID, map[string]any{"event_id": eventID, "event_type": eventType})
	}) {
		httpx.JSON(w, 200, map[string]bool{"deleted": true})
	}
}

type typeCount struct {
	EventType string `json:"event_type"`
	Count     int    `json:"count"`
}

type zoneCount struct {
	Zone  string `json:"zone"`
	Count int    `json:"count"`
}

type cellCount struct {
	EventType string `json:"event_type"`
	Zone      string `json:"zone"`
	Count     int    `json:"count"`
}

// zoneSummaryOut counts events by type, by zone and by type x zone. Events without a zone are
// counted in total and by_type, and reported as unzoned rather than guessed into a cell.
type zoneSummaryOut struct {
	MatchID string      `json:"match_id,omitempty"`
	Total   int         `json:"total"`
	Unzoned int         `json:"unzoned"`
	ByType  []typeCount `json:"by_type"`
	ByZone  []zoneCount `json:"by_zone"`
	Cells   []cellCount `json:"cells"`
}

type tagged struct{ eventType, zone string }

func summariseTags(events []tagged) zoneSummaryOut {
	out := zoneSummaryOut{ByType: []typeCount{}, ByZone: []zoneCount{}, Cells: []cellCount{}}
	byType := map[string]int{}
	byZone := map[string]int{}
	cells := map[[2]string]int{}
	for _, event := range events {
		out.Total++
		byType[event.eventType]++
		if event.zone == "" {
			out.Unzoned++
			continue
		}
		byZone[event.zone]++
		cells[[2]string{event.eventType, event.zone}]++
	}
	// The vocabulary order keeps the output stable; legacy values outside it are appended.
	for _, name := range EventTypes {
		if count := byType[name]; count > 0 {
			out.ByType = append(out.ByType, typeCount{name, count})
			delete(byType, name)
		}
	}
	legacy := make([]string, 0, len(byType))
	for name := range byType {
		legacy = append(legacy, name)
	}
	sort.Strings(legacy)
	for _, name := range legacy {
		out.ByType = append(out.ByType, typeCount{name, byType[name]})
	}
	for _, zone := range Zones {
		if count := byZone[zone]; count > 0 {
			out.ByZone = append(out.ByZone, zoneCount{zone, count})
		}
	}
	for key, count := range cells {
		out.Cells = append(out.Cells, cellCount{key[0], key[1], count})
	}
	sort.Slice(out.Cells, func(i, j int) bool {
		if out.Cells[i].Count != out.Cells[j].Count {
			return out.Cells[i].Count > out.Cells[j].Count
		}
		if out.Cells[i].EventType != out.Cells[j].EventType {
			return out.Cells[i].EventType < out.Cells[j].EventType
		}
		return out.Cells[i].Zone < out.Cells[j].Zone
	})
	return out
}

func summarise(matchID string, events []Event) zoneSummaryOut {
	tags := make([]tagged, 0, len(events))
	for _, event := range events {
		tags = append(tags, tagged{event.EventType, event.Zone})
	}
	out := summariseTags(tags)
	out.MatchID = matchID
	return out
}

func (s *Service) eventSummary(w http.ResponseWriter, r *http.Request) {
	var out zoneSummaryOut
	if s.run(w, r, func(tx pgx.Tx) error {
		match, err := s.loadMatch(r.Context(), tx, chi.URLParam(r, "match"), false)
		if err != nil {
			return err
		}
		events, err := loadEvents(r.Context(), tx, match.ID)
		if err != nil {
			return err
		}
		out = summarise(match.ID, events)
		return nil
	}) {
		httpx.JSON(w, 200, out)
	}
}
