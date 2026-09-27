package curriculum

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/ai"
	"github.com/football-coach-ai/api/internal/auth"
)

// Tools are the read-only chat tools this module contributes.
func (s *Service) Tools() []ai.Tool {
	return []ai.Tool{{
		Name: "get_active_curriculum",
		Description: "The active team's current curriculum: its development objectives, the block planned for today with its " +
			"technical, tactical, physical, psychological and social focus, session outlines and linked sessions, and the next " +
			"blocks. Falls back to the latest draft, flagged as not yet approved. Use it before recommending what to train next.",
		Parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{}},
		Run: func(ctx context.Context, scope ai.ToolScope, _ map[string]any) (map[string]any, error) {
			var result map[string]any
			err := scope.Query(ctx, func(tx pgx.Tx) error {
				var err error
				result, err = s.activeSummary(auth.WithPrincipal(ctx, scope.Principal), tx, scope.TeamID)
				return err
			})
			return result, err
		},
	}}
}

// chooseCurriculum prefers the approved plan running today, then the next one to start, then the
// one that ended most recently; drafts are only a fallback and are labelled as such.
func chooseCurriculum(active []Curriculum, draft *Curriculum, today string) (*Curriculum, bool) {
	var upcoming, past *Curriculum
	for index := range active {
		c := &active[index]
		switch {
		case c.StartDate <= today && today <= c.EndDate:
			return c, false
		case c.StartDate > today:
			if upcoming == nil || c.StartDate < upcoming.StartDate {
				upcoming = c
			}
		default:
			if past == nil || c.EndDate > past.EndDate {
				past = c
			}
		}
	}
	if upcoming != nil {
		return upcoming, false
	}
	if past != nil {
		return past, false
	}
	return draft, draft != nil
}

func (s *Service) activeSummary(ctx context.Context, tx pgx.Tx, teamID string) (map[string]any, error) {
	p := auth.Current(ctx)
	location, err := organizationLocation(ctx, tx)
	if err != nil {
		return nil, err
	}
	today := formatDate(dateOf(s.now(), location))
	rows, err := tx.Query(ctx, `SELECT `+curriculumColumns+` FROM curricula c
	 WHERE c.organization_id=$1 AND c.team_id=$2 AND c.status='ACTIVE' ORDER BY c.start_date LIMIT 20`, p.OrganizationID, teamID)
	if err != nil {
		return nil, err
	}
	var active []Curriculum
	for rows.Next() {
		c, err := scanCurriculum(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		active = append(active, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var draft *Curriculum
	if len(active) == 0 {
		c, err := scanCurriculum(tx.QueryRow(ctx, `SELECT `+curriculumColumns+` FROM curricula c
		 WHERE c.organization_id=$1 AND c.team_id=$2 AND c.status='DRAFT' ORDER BY c.updated_at DESC LIMIT 1`, p.OrganizationID, teamID))
		if err != nil && err != pgx.ErrNoRows {
			return nil, err
		}
		if err == nil {
			draft = &c
		}
	}
	chosen, isDraft := chooseCurriculum(active, draft, today)
	if chosen == nil {
		return map[string]any{"curriculum": nil, "today": today,
			"note": "This team has no curriculum yet. Suggest building one on the Curriculum page instead of inventing a plan."}, nil
	}
	blocks, err := loadBlocks(ctx, tx, p.OrganizationID, chosen.ID)
	if err != nil {
		return nil, err
	}
	result := map[string]any{
		"today": today,
		"curriculum": map[string]any{
			"title": chosen.Title, "status": chosen.Status, "is_draft": isDraft, "origin": chosen.Origin,
			"start_date": chosen.StartDate, "end_date": chosen.EndDate, "description": clip(chosen.Description, 600),
			"development_objectives": chosen.DevelopmentObjectives, "sessions_per_week": chosen.SessionsPerWeek,
		},
	}
	if isDraft {
		result["note"] = "This curriculum is a draft the coach has not approved. Say so when you refer to it."
	}
	current := -1
	for index, block := range blocks {
		if block.StartDate <= today && today <= block.EndDate {
			current = index
			break
		}
	}
	next := 0
	switch {
	case current >= 0:
		result["current_block"] = blockSummary(blocks[current], location, true)
		next = current + 1
	case today < chosen.StartDate:
		result["current_block"] = nil
		result["note"] = joinNote(result["note"], "The curriculum has not started yet; it starts on "+chosen.StartDate+".")
	default:
		result["current_block"] = nil
		// Between blocks or after the end: the next block is the first one that starts after today.
		next = len(blocks)
		for index, block := range blocks {
			if block.StartDate > today {
				next = index
				break
			}
		}
		if next == len(blocks) {
			result["note"] = joinNote(result["note"], "Every block of this curriculum has finished.")
		}
	}
	upcoming := make([]map[string]any, 0, 3)
	for index := next; index < len(blocks) && len(upcoming) < 3; index++ {
		upcoming = append(upcoming, blockSummary(blocks[index], location, false))
	}
	result["next_blocks"] = upcoming
	return result, nil
}

func joinNote(existing any, note string) string {
	if text, ok := existing.(string); ok && text != "" {
		return text + " " + note
	}
	return note
}

func blockSummary(block Block, location *time.Location, detailed bool) map[string]any {
	summary := map[string]any{
		"sequence": block.Sequence, "title": block.Title, "start_date": block.StartDate, "end_date": block.EndDate,
		"technical_focus": block.TechnicalFocus, "tactical_focus": block.TacticalFocus,
	}
	if !detailed {
		return summary
	}
	summary["physical_focus"] = block.PhysicalFocus
	summary["psychological_focus"] = block.PsychologicalFocus
	summary["social_focus"] = block.SocialFocus
	summary["session_outlines"] = block.SessionOutlines
	summary["assessment"] = block.Assessment
	summary["success_indicators"] = block.SuccessIndicators
	sessions := make([]map[string]any, 0, len(block.Sessions))
	for _, session := range block.Sessions {
		item := map[string]any{"title": session.Title, "status": session.Status, "training_load": session.TrainingLoad}
		if session.ScheduledAt != nil {
			item["scheduled_at"] = session.ScheduledAt.In(location).Format(time.RFC3339)
		}
		sessions = append(sessions, item)
	}
	summary["linked_sessions"] = sessions
	return summary
}
