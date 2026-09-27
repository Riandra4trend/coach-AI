package matches

import (
	"context"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

// PlayerStat is one line of a match's player sheet, joined to the player's name.
type PlayerStat struct {
	PlayerID           string `json:"player_id"`
	FirstName          string `json:"first_name"`
	LastName           string `json:"last_name"`
	ShirtNumber        *int   `json:"shirt_number"`
	Position           string `json:"position"`
	Started            bool   `json:"started"`
	Minutes            int    `json:"minutes"`
	Goals              int    `json:"goals"`
	Assists            int    `json:"assists"`
	Shots              *int   `json:"shots"`
	ShotsOnTarget      *int   `json:"shots_on_target"`
	Passes             *int   `json:"passes"`
	PassesCompleted    *int   `json:"passes_completed"`
	ProgressivePasses  *int   `json:"progressive_passes"`
	Dribbles           *int   `json:"dribbles"`
	SuccessfulDribbles *int   `json:"successful_dribbles"`
	Duels              *int   `json:"duels"`
	DuelsWon           *int   `json:"duels_won"`
	Recoveries         *int   `json:"recoveries"`
	Interceptions      *int   `json:"interceptions"`
	Tackles            *int   `json:"tackles"`
	Turnovers          *int   `json:"turnovers"`
}

func loadPlayerStats(ctx context.Context, tx pgx.Tx, matchID string) ([]PlayerStat, error) {
	p := auth.Current(ctx)
	rows, err := tx.Query(ctx, `SELECT s.player_id::text,pl.first_name,pl.last_name,pl.shirt_number,pl.position,s.started,s.minutes,
	 s.goals,s.assists,s.shots,s.shots_on_target,s.passes,s.passes_completed,s.progressive_passes,s.dribbles,s.successful_dribbles,
	 s.duels,s.duels_won,s.recoveries,s.interceptions,s.tackles,s.turnovers
	 FROM player_match_stats s JOIN players pl ON pl.organization_id=s.organization_id AND pl.id=s.player_id
	 WHERE s.organization_id=$1 AND s.match_id=$2
	 ORDER BY s.started DESC,s.minutes DESC,pl.shirt_number NULLS LAST,pl.first_name,pl.id`, p.OrganizationID, matchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]PlayerStat, 0)
	for rows.Next() {
		var s PlayerStat
		if err := rows.Scan(&s.PlayerID, &s.FirstName, &s.LastName, &s.ShirtNumber, &s.Position, &s.Started, &s.Minutes,
			&s.Goals, &s.Assists, &s.Shots, &s.ShotsOnTarget, &s.Passes, &s.PassesCompleted, &s.ProgressivePasses,
			&s.Dribbles, &s.SuccessfulDribbles, &s.Duels, &s.DuelsWon, &s.Recoveries, &s.Interceptions, &s.Tackles,
			&s.Turnovers); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

type statInput struct {
	PlayerID           string `json:"player_id"`
	Started            bool   `json:"started"`
	Minutes            *int   `json:"minutes"`
	Goals              *int   `json:"goals"`
	Assists            *int   `json:"assists"`
	Shots              *int   `json:"shots"`
	ShotsOnTarget      *int   `json:"shots_on_target"`
	Passes             *int   `json:"passes"`
	PassesCompleted    *int   `json:"passes_completed"`
	ProgressivePasses  *int   `json:"progressive_passes"`
	Dribbles           *int   `json:"dribbles"`
	SuccessfulDribbles *int   `json:"successful_dribbles"`
	Duels              *int   `json:"duels"`
	DuelsWon           *int   `json:"duels_won"`
	Recoveries         *int   `json:"recoveries"`
	Interceptions      *int   `json:"interceptions"`
	Tackles            *int   `json:"tackles"`
	Turnovers          *int   `json:"turnovers"`
}

type sheetInput struct {
	StatsVersion *int        `json:"stats_version"`
	Items        []statInput `json:"items"`
}

const maxSheetLines = 60

// validateSheet checks every line on its own and the sheet as a whole. Messages name the line,
// because the coach is looking at a table, not at identifiers.
func validateSheet(in *sheetInput) error {
	if in.StatsVersion == nil || *in.StatsVersion < 0 {
		return fail(400, "Include the stats_version you are editing (0 when the sheet has never been saved).")
	}
	// A missing list must not read as "clear the sheet": only an explicit [] does that.
	if in.Items == nil {
		return fail(400, "Include items: every player line on the sheet, or an empty list to clear it.")
	}
	if len(in.Items) > maxSheetLines {
		return fail(400, "A player sheet can hold at most "+strconv.Itoa(maxSheetLines)+" players.")
	}
	seen := map[string]bool{}
	starters := 0
	zero := 0
	for index := range in.Items {
		item := &in.Items[index]
		line := "Line " + strconv.Itoa(index+1) + ": "
		if !auth.ValidID(item.PlayerID) {
			return fail(400, line+"player_id must be a valid player identifier.")
		}
		if seen[item.PlayerID] {
			return fail(400, line+"this player already appears on the sheet.")
		}
		seen[item.PlayerID] = true
		if item.Minutes == nil || *item.Minutes < 0 || *item.Minutes > 150 {
			return fail(400, line+"minutes played must be between 0 and 150.")
		}
		if item.Goals == nil {
			item.Goals = &zero
		}
		if item.Assists == nil {
			item.Assists = &zero
		}
		if item.Started {
			starters++
		}
		counts := []struct {
			value *int
			label string
			max   int
		}{
			{item.Goals, "goals", 20}, {item.Assists, "assists", 20}, {item.Shots, "shots", 100},
			{item.ShotsOnTarget, "shots on target", 100}, {item.Passes, "passes", 1000},
			{item.PassesCompleted, "passes completed", 1000}, {item.ProgressivePasses, "progressive passes", 1000},
			{item.Dribbles, "dribbles", 200}, {item.SuccessfulDribbles, "successful dribbles", 200},
			{item.Duels, "duels", 300}, {item.DuelsWon, "duels won", 300}, {item.Recoveries, "recoveries", 300},
			{item.Interceptions, "interceptions", 300}, {item.Tackles, "tackles", 300}, {item.Turnovers, "turnovers", 300},
		}
		for _, count := range counts {
			if err := countField(count.value, count.max, line+count.label); err != nil {
				return err
			}
		}
		pairs := []struct {
			done, attempted *int
			doneLabel       string
			attemptedLabel  string
		}{
			{item.ShotsOnTarget, item.Shots, "shots on target", "shots"},
			{item.PassesCompleted, item.Passes, "passes completed", "passes"},
			{item.SuccessfulDribbles, item.Dribbles, "successful dribbles", "dribbles"},
			{item.DuelsWon, item.Duels, "duels won", "duels"},
		}
		for _, pair := range pairs {
			if err := completedWithin(pair.done, pair.attempted, pair.doneLabel, pair.attemptedLabel); err != nil {
				return fail(400, line+err.Error())
			}
		}
	}
	if starters > 11 {
		return fail(400, "At most 11 players can be marked as starters.")
	}
	return nil
}

type sheetOut struct {
	MatchID      string       `json:"match_id"`
	StatsVersion int          `json:"stats_version"`
	Items        []PlayerStat `json:"items"`
}

// replacePlayerStats swaps the whole sheet in one transaction, bound to the sheet version the
// coach loaded, so two people entering statistics cannot silently overwrite each other.
func (s *Service) replacePlayerStats(w http.ResponseWriter, r *http.Request) {
	var in sheetInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	if err := validateSheet(&in); err != nil {
		respond(w, r, err)
		return
	}
	id := chi.URLParam(r, "match")
	p := auth.Current(r.Context())
	out := sheetOut{MatchID: id}
	if s.run(w, r, func(tx pgx.Tx) error {
		match, err := s.loadMatch(r.Context(), tx, id, true)
		if err != nil {
			return err
		}
		if match.StatsVersion != *in.StatsVersion {
			return fail(409, "The player sheet changed since you opened it. Reload and reapply your edits.")
		}
		if match.Status != "COMPLETED" && len(in.Items) > 0 {
			return fail(409, "Mark the match as COMPLETED with its score before recording player statistics.")
		}
		ids := make([]string, 0, len(in.Items))
		goals := 0
		for _, item := range in.Items {
			ids = append(ids, item.PlayerID)
			goals += *item.Goals
		}
		var squad int
		if err := tx.QueryRow(r.Context(), `SELECT count(*)::int FROM players WHERE organization_id=$1 AND team_id=$2 AND id=ANY($3::uuid[])`,
			p.OrganizationID, match.TeamID, ids).Scan(&squad); err != nil {
			return err
		}
		if squad != len(ids) {
			return fail(400, "Every player on the sheet must belong to this match's team.")
		}
		if match.ScoreFor != nil && goals > *match.ScoreFor {
			return fail(400, "Players are credited with "+strconv.Itoa(goals)+" goals but the team scored "+strconv.Itoa(*match.ScoreFor)+".")
		}
		if _, err := tx.Exec(r.Context(), `DELETE FROM player_match_stats WHERE organization_id=$1 AND match_id=$2`, p.OrganizationID, id); err != nil {
			return err
		}
		for _, item := range in.Items {
			if _, err := tx.Exec(r.Context(), `INSERT INTO player_match_stats(id,organization_id,match_id,player_id,started,minutes,goals,
			 assists,shots,shots_on_target,passes,passes_completed,progressive_passes,dribbles,successful_dribbles,duels,duels_won,
			 recoveries,interceptions,tackles,turnovers) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)`,
				store.NewID(), p.OrganizationID, id, item.PlayerID, item.Started, *item.Minutes, *item.Goals, *item.Assists,
				item.Shots, item.ShotsOnTarget, item.Passes, item.PassesCompleted, item.ProgressivePasses, item.Dribbles,
				item.SuccessfulDribbles, item.Duels, item.DuelsWon, item.Recoveries, item.Interceptions, item.Tackles,
				item.Turnovers); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(r.Context(), `UPDATE matches SET stats_version=stats_version+1,updated_at=now()
		 WHERE organization_id=$1 AND id=$2 RETURNING stats_version`, p.OrganizationID, id).Scan(&out.StatsVersion); err != nil {
			return err
		}
		if out.Items, err = loadPlayerStats(r.Context(), tx, id); err != nil {
			return err
		}
		return audit(r.Context(), tx, "match.player_stats_replaced", "match", id, map[string]any{"players": len(in.Items), "stats_version": out.StatsVersion})
	}) {
		httpx.JSON(w, 200, out)
	}
}
