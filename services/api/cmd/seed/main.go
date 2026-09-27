package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
	_ "time/tzdata" // Asia/Jakarta also where the system has no zone database

	"github.com/jackc/pgx/v5"

	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/store"
	"github.com/football-coach-ai/api/internal/training"
)

// The seed creates clearly labelled sample data for local development and demonstrations.
// Every record it writes says so, so demonstration numbers are never mistaken for real ones.
func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo})))
	email := flag.String("email", "", "email address of the account that will own the sample academy")
	name := flag.String("name", "Sample Head Coach", "display name for the sample account")
	flag.Parse()
	if strings.TrimSpace(*email) == "" {
		slog.Error("provide -email, the address you will sign in with")
		os.Exit(1)
	}
	if err := run(strings.ToLower(strings.TrimSpace(*email)), *name); err != nil {
		slog.Error("seeding failed", "error", err.Error())
		os.Exit(1)
	}
}

type teamSeed struct {
	name     string
	ageGroup string
	players  int
	days     []string
	duration int
	// startMinutes is the training start after midnight; the teams share the main pitch one after another.
	startMinutes int
	matchMinutes int
}

func run(email, name string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.Env == "production" {
		return fmt.Errorf("refusing to write sample data into a production environment")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := store.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Pool.Close()

	var userID string
	err = db.Pool.QueryRow(ctx, `SELECT id::text FROM users WHERE lower(email)=$1 ORDER BY created_at LIMIT 1`, email).Scan(&userID)
	if err == pgx.ErrNoRows {
		err = db.Pool.QueryRow(ctx, `INSERT INTO users(id,email,name) VALUES($1,$2,$3) RETURNING id::text`,
			store.NewID(), email, "[Sample] "+name).Scan(&userID)
	}
	if err != nil {
		return err
	}

	orgID := store.NewID()
	teams := []teamSeed{
		{"U10 Garuda", "U10", 12, []string{"TUESDAY", "THURSDAY"}, 60, 16 * 60, 50},
		{"U12 Garuda", "U12", 14, []string{"TUESDAY", "THURSDAY"}, 75, 17*60 + 15, 60},
		{"U14 Garuda", "U14", 16, []string{"MONDAY", "WEDNESDAY", "FRIDAY"}, 90, 18*60 + 45, 70},
	}
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return err
	}
	now := time.Now()
	var firstTeam, facilityID string
	seeded := make([]seededTeam, 0, len(teams))
	err = db.WithIdentity(ctx, orgID, userID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO organizations(id,name,timezone) VALUES($1,$2,$3)`,
			orgID, "Garuda Football Academy (sample data)", "Asia/Jakarta"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER')`, orgID, userID); err != nil {
			return err
		}
		academyID := store.NewID()
		if _, err := tx.Exec(ctx, `INSERT INTO academies(id,organization_id,name,location) VALUES($1,$2,$3,$4)`,
			academyID, orgID, "Garuda Academy (sample)", "Bandung, Indonesia"); err != nil {
			return err
		}
		facilityID = store.NewID()
		if _, err := tx.Exec(ctx, `INSERT INTO facilities(id,organization_id,name,location,capacity) VALUES($1,$2,$3,$4,$5)`,
			facilityID, orgID, "Main pitch (sample)", "Bandung", 2); err != nil {
			return err
		}
		equipment := []struct {
			name     string
			quantity int
		}{{"football", 16}, {"cone", 40}, {"flat marker", 30}, {"bib", 24}, {"mini goal", 4}, {"pole", 12}}
		for _, item := range equipment {
			if _, err := tx.Exec(ctx, `INSERT INTO equipment_inventory(id,organization_id,name,quantity,condition,location)
			 VALUES($1,$2,$3,$4,'GOOD','Equipment store')`, store.NewID(), orgID, item.name, item.quantity); err != nil {
				return err
			}
		}
		for index, team := range teams {
			teamID := store.NewID()
			if index == 0 {
				firstTeam = teamID
			}
			current := seededTeam{id: teamID, seed: team}
			if _, err := tx.Exec(ctx, `INSERT INTO teams(id,organization_id,academy_id,name,age_group,level,season,formation,
			 philosophy,training_days,duration_minutes) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
				teamID, orgID, academyID, team.name, team.ageGroup, "Academy", "2026/2027", "1-4-3-3",
				"Sample philosophy: build from the back, create overloads in midfield, press immediately after losing the ball.",
				team.days, team.duration); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO team_assignments(organization_id,user_id,team_id) VALUES($1,$2,$3)`, orgID, userID, teamID); err != nil {
				return err
			}
			positions := []string{"GOALKEEPER", "DEFENDER", "DEFENDER", "MIDFIELDER", "MIDFIELDER", "FORWARD"}
			for number := 1; number <= team.players; number++ {
				status := "AVAILABLE"
				if number == team.players {
					status = "INJURED"
				}
				playerID := store.NewID()
				if _, err := tx.Exec(ctx, `INSERT INTO players(id,organization_id,team_id,first_name,last_name,position,
				 dominant_foot,shirt_number,status,notes) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
					playerID, orgID, teamID, "Sample Player", fmt.Sprintf("%s-%02d", team.ageGroup, number),
					positions[number%len(positions)], "RIGHT", number, status, "Sample record for demonstration."); err != nil {
					return err
				}
				current.players = append(current.players, seededPlayer{id: playerID, position: positions[number%len(positions)], status: status})
			}
			if _, err := tx.Exec(ctx, `INSERT INTO coach_observations(id,organization_id,team_id,category,observation,severity,tags,created_by)
			 VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, store.NewID(), orgID, teamID, "TACTICAL",
				"Sample observation: midfielders rarely scan before receiving, so the first touch goes backwards under pressure.",
				"HIGH", []string{"receiving", "scanning", "build_up"}, userID); err != nil {
				return err
			}
			// Five Saturday results a week apart give the match and analytics screens a trend to show.
			samples := []struct {
				opponent                                                   string
				venue                                                      string
				scoreFor, scoreAgainst, possession, shots, onTarget        int
				passes, completed, progressive, finalThird, turnovers, rec int
			}{
				{"Sample Opponent FC", "HOME", 1, 2, 48, 7, 3, 312, 241, 28, 14, 23, 31},
				{"Sample Rovers", "AWAY", 2, 2, 52, 9, 4, 338, 262, 31, 17, 21, 29},
				{"Sample United", "HOME", 3, 1, 57, 12, 6, 365, 297, 36, 22, 18, 34},
				{"Sample City", "AWAY", 0, 1, 44, 5, 1, 290, 214, 22, 11, 27, 26},
				{"Sample Athletic", "HOME", 2, 0, 55, 11, 5, 351, 283, 34, 20, 19, 33},
			}
			for number, sample := range samples {
				matchID := store.NewID()
				if _, err := tx.Exec(ctx, `INSERT INTO matches(id,organization_id,team_id,opponent,competition,match_type,starts_at,
				 location,venue,score_for,score_against,formation,possession,shots,shots_on_target,passes,passes_completed,
				 progressive_passes,final_third_entries,turnovers,recoveries,duels_won,notes,status)
				 VALUES($1,$2,$3,$4,'Sample League','LEAGUE',$5,'Bandung',$6,$7,$8,'1-4-3-3',$9,$10,$11,$12,$13,$14,$15,$16,$17,19,
				 'Sample match record for demonstration.','COMPLETED')`,
					matchID, orgID, teamID, sample.opponent, at(lastSaturday(date(now, loc)).AddDate(0, 0, -7*number), 15*60), sample.venue,
					sample.scoreFor, sample.scoreAgainst, sample.possession, sample.shots, sample.onTarget, sample.passes,
					sample.completed, sample.progressive, sample.finalThird, sample.turnovers, sample.rec); err != nil {
					return err
				}
				current.matches = append(current.matches, seededMatch{id: matchID,
					starts:   at(lastSaturday(date(now, loc)).AddDate(0, 0, -7*number), 15*60),
					scoreFor: sample.scoreFor, scoreAgainst: sample.scoreAgainst})
				if number > 0 {
					continue
				}
				// Zone-tagged turnovers on the latest match, matching the sample observation above.
				for index, zone := range []string{"MID_CENTRE", "MID_CENTRE", "MID_CENTRE", "DEF_CENTRE", "MID_LEFT", "ATT_RIGHT"} {
					minute, period := 8+index*13, "FIRST_HALF"
					if minute > 45 {
						period = "SECOND_HALF"
					}
					if _, err := tx.Exec(ctx, `INSERT INTO match_events(id,organization_id,match_id,minute,period,event_type,zone,note,created_by)
					 VALUES($1,$2,$3,$4,$5,'TURNOVER',$6,'Sample event',$7)`, store.NewID(), orgID, matchID, minute, period, zone, userID); err != nil {
						return err
					}
				}
			}
			seeded = append(seeded, current)
		}
		return nil
	})
	if err != nil {
		return err
	}

	plan := training.Plan{
		Title:            "Receiving under pressure (sample session)",
		PrimaryObjective: "Improve first touch and body orientation when receiving in midfield",
		DurationMinutes:  75,
		TrainingLoad:     "MEDIUM",
		PlayerCount:      14,
		WhyThisSession:   "Sample session: the recorded observation and the last match both point to losses of possession after receiving under back pressure.",
		Activities: []training.Activity{
			{Title: "Activation and passing rhythm", DurationMinutes: 15, Objective: "Raise intensity and quality of first touch",
				Setup: "20x20m grid, groups of four, two balls per group", Rules: []string{"Two touch maximum", "Receive across the body"},
				CoachingPoints: []string{"Check the far shoulder before the ball arrives", "Open the hips to the next pass"},
				Progressions:   []string{"One touch"}, Regressions: []string{"Unlimited touches"},
				Equipment: []training.Equipment{{Name: "cone", Quantity: 8}, {Name: "football", Quantity: 6}}},
			{Title: "Receiving with a marker behind", DurationMinutes: 20, Objective: "Protect the ball and turn away from pressure",
				Setup: "12x12m squares, 3v1 with a passive marker", Rules: []string{"Defender starts one metre behind the receiver"},
				CoachingPoints: []string{"Feel the defender, then choose the turn", "First touch out of the pressure line"},
				Progressions:   []string{"Active defender"}, Regressions: []string{"Defender walks"},
				Equipment: []training.Equipment{{Name: "cone", Quantity: 12}, {Name: "bib", Quantity: 6}, {Name: "football", Quantity: 4}}},
			{Title: "4v4 plus three positional game", DurationMinutes: 25, Objective: "Find the free player under realistic pressure",
				Setup: "30x25m with three neutral players", Rules: []string{"Neutrals play with the team in possession", "Six passes score a point"},
				CoachingPoints: []string{"Scan before receiving", "Support angles behind the pressing line"},
				Progressions:   []string{"Limit neutrals to two touches"}, Regressions: []string{"Add a fourth neutral"},
				Equipment: []training.Equipment{{Name: "bib", Quantity: 12}, {Name: "cone", Quantity: 10}, {Name: "football", Quantity: 4}}},
			{Title: "7v7 game with build-up zones", DurationMinutes: 10, Objective: "Apply the session in a game picture",
				Setup: "50x40m with two build-up zones", Rules: []string{"A goal after playing through the zone counts double"},
				CoachingPoints: []string{"Receive on the back foot", "Play forward when the picture allows"},
				Progressions:   []string{"Man marking in the build-up zone"}, Regressions: []string{"One free player in the zone"},
				Equipment: []training.Equipment{{Name: "mini goal", Quantity: 2}, {Name: "bib", Quantity: 6}, {Name: "football", Quantity: 2}}},
			{Title: "Reflection", DurationMinutes: 5, Objective: "Confirm what the players noticed",
				Setup: "Group circle", Rules: []string{}, CoachingPoints: []string{"Ask two players what they saw before receiving"},
				Progressions: []string{}, Regressions: []string{}, Equipment: []training.Equipment{}},
		},
		Equipment: []training.Equipment{{Name: "cone", Quantity: 30}, {Name: "football", Quantity: 16},
			{Name: "bib", Quantity: 24}, {Name: "mini goal", Quantity: 2}},
		SuccessMetrics: []string{"Players scan before more than half of their receptions", "Fewer backward first touches under pressure"},
		SourceIDs:      []string{},
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	if err := training.ValidatePlan(raw); err != nil {
		return fmt.Errorf("the sample session does not satisfy plan validation: %w", err)
	}
	err = db.WithIdentity(ctx, orgID, userID, func(tx pgx.Tx) error {
		if _, err := training.Insert(ctx, tx, orgID, firstTeam, userID, "COACH_CREATED", raw); err != nil {
			return err
		}
		return seedActivity(ctx, tx, orgID, userID, facilityID, loc, now, seeded)
	})
	if err != nil {
		return err
	}
	slog.Info("sample academy created", "organization", orgID, "email", email,
		"note", "All seeded records are labelled as sample data")
	return nil
}
