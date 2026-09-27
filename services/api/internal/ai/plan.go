package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/training"
)

func stringList(description string) *genai.Schema {
	return &genai.Schema{Type: genai.TypeArray, Items: &genai.Schema{Type: genai.TypeString}, Description: description}
}

func equipmentList(description string) *genai.Schema {
	return &genai.Schema{Type: genai.TypeArray, Description: description, Items: &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"name":     {Type: genai.TypeString},
			"quantity": {Type: genai.TypeInteger},
		},
		Required: []string{"name", "quantity"},
	}}
}

// planSchema constrains the model's shape. The football rules are enforced afterwards in Go,
// because a schema cannot express "activity durations must add up to the session length".
func planSchema() *genai.Schema {
	activity := &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"title":            {Type: genai.TypeString},
			"duration_minutes": {Type: genai.TypeInteger},
			"objective":        {Type: genai.TypeString},
			"setup":            {Type: genai.TypeString, Description: "Pitch dimensions, organisation and player numbers."},
			"rules":            stringList("Rules and constraints of the activity."),
			"coaching_points":  stringList("What the coach looks for and intervenes on."),
			"progressions":     stringList("How to make it harder."),
			"regressions":      stringList("How to make it easier."),
			"equipment":        equipmentList("Equipment this activity needs."),
		},
		Required: []string{"title", "duration_minutes", "objective", "setup", "rules", "coaching_points", "progressions", "regressions", "equipment"},
	}
	return &genai.Schema{
		Type: genai.TypeObject,
		Properties: map[string]*genai.Schema{
			"title":             {Type: genai.TypeString},
			"primary_objective": {Type: genai.TypeString},
			"duration_minutes":  {Type: genai.TypeInteger},
			"training_load":     {Type: genai.TypeString, Enum: []string{"LOW", "MEDIUM", "HIGH", "RECOVERY"}},
			"player_count":      {Type: genai.TypeInteger},
			"why_this_session":  {Type: genai.TypeString, Description: "Why this session now, tied to the team's own data."},
			"activities":        {Type: genai.TypeArray, Items: activity},
			"equipment":         equipmentList("Total equipment for the session; must cover every activity."),
			"success_metrics":   stringList("Observable indicators the objective was met."),
			"source_ids":        stringList("source_id values from retrieved knowledge that informed this plan. Use only identifiers that were provided to you."),
		},
		Required: []string{"title", "primary_objective", "duration_minutes", "training_load", "player_count",
			"why_this_session", "activities", "equipment", "success_metrics", "source_ids"},
	}
}

func (s *Service) proposeTraining(ctx context.Context, tc *toolContext, conversation Conversation,
	message, teamContext, answer string, intent classification) (*training.Session, []Usage, error) {
	p := auth.Current(ctx)
	var usage []Usage
	equipment, err := s.equipmentSummary(ctx, tc)
	if err != nil {
		return nil, usage, err
	}
	var builder strings.Builder
	builder.WriteString("Draft one training session for this team.\n\nTeam context:\n")
	builder.WriteString(teamContext)
	if equipment != "" {
		builder.WriteString("\nEquipment the academy owns (plan within these quantities where possible):\n" + equipment)
	}
	if len(tc.citations) > 0 {
		builder.WriteString("\nRetrieved coaching knowledge you may cite by source_id:\n")
		for _, citation := range tc.citations {
			fmt.Fprintf(&builder, "- source_id=%s | %s (page %d)\n%s\n", citation.ID, citation.Title, citation.Page, citation.Excerpt)
		}
	}
	if strings.TrimSpace(answer) != "" {
		builder.WriteString("\nYour analysis for the coach (the session must match it):\n" + answer)
	}
	builder.WriteString("\nCoach's request:\n" + message)
	if intent.DurationMinutes > 0 {
		fmt.Fprintf(&builder, "\nThe session must last exactly %d minutes.", intent.DurationMinutes)
	}
	if intent.PlayerCount > 0 {
		fmt.Fprintf(&builder, "\nPlan for exactly %d players.", intent.PlayerCount)
	}
	builder.WriteString("\n\nHard requirements: activity durations must sum exactly to duration_minutes; " +
		"every activity's equipment must be included in the session equipment totals; " +
		"source_ids may only contain identifiers listed above, and must be empty if none apply.")

	prompt := builder.String()
	schema := planSchema()
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		var raw json.RawMessage
		attemptPrompt := prompt
		if lastErr != nil {
			attemptPrompt += "\n\nYour previous attempt was rejected by the platform: " + lastErr.Error() + "\nFix exactly that problem."
		}
		planUsage, err := s.gemini.GenerateJSON(ctx, planInstruction, attemptPrompt, schema, &raw)
		usage = append(usage, planUsage)
		if err != nil {
			lastErr = err
			continue
		}
		cleaned, err := s.authorizeSources(ctx, p.OrganizationID, raw, tc)
		if err != nil {
			lastErr = err
			continue
		}
		if err := training.ValidatePlan(cleaned); err != nil {
			lastErr = err
			continue
		}
		var session training.Session
		err = s.store.WithIdentity(ctx, p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
			if err := auth.CheckTeam(ctx, tx, conversation.TeamID); err != nil {
				return err
			}
			var err error
			session, err = training.Insert(ctx, tx, p.OrganizationID, conversation.TeamID, p.UserID, "AI_GENERATED", cleaned)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `INSERT INTO audit_logs(id,organization_id,actor_id,action,resource_type,resource_id,metadata)
			 VALUES(gen_random_uuid(),$1,$2,'training.ai_drafted','training_session',$3,$4)`,
				p.OrganizationID, p.UserID, session.ID, []byte(`{"conversation":"`+conversation.ID+`"}`))
			return err
		})
		if err != nil {
			lastErr = err
			continue
		}
		return &session, usage, nil
	}
	return nil, usage, lastErr
}

// authorizeSources drops any citation the model produced that this organization cannot
// currently read, so a stored plan never carries an invented or stale reference.
func (s *Service) authorizeSources(ctx context.Context, orgID string, raw json.RawMessage, tc *toolContext) ([]byte, error) {
	var plan map[string]any
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, fmt.Errorf("the model returned malformed plan JSON: %w", err)
	}
	claimed, _ := plan["source_ids"].([]any)
	offered := map[string]bool{}
	for _, citation := range tc.citations {
		offered[citation.ID] = true
	}
	candidates := make([]string, 0, len(claimed))
	for _, value := range claimed {
		if id, ok := value.(string); ok && offered[id] {
			candidates = append(candidates, id)
		}
	}
	authorized, err := s.retriever.Reauthorize(ctx, orgID, candidates)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(authorized))
	for _, citation := range authorized {
		ids = append(ids, citation.ID)
	}
	plan["source_ids"] = ids
	return json.Marshal(plan)
}

func (s *Service) equipmentSummary(ctx context.Context, tc *toolContext) (string, error) {
	var builder strings.Builder
	err := s.store.WithIdentity(ctx, tc.principal.OrganizationID, tc.principal.UserID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT name,sum(quantity)::int FROM equipment_inventory
		 WHERE organization_id=$1 AND condition<>'BROKEN' GROUP BY name ORDER BY name LIMIT 60`, tc.principal.OrganizationID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			var quantity int
			if err := rows.Scan(&name, &quantity); err != nil {
				return err
			}
			fmt.Fprintf(&builder, "- %s: %d\n", name, quantity)
		}
		return rows.Err()
	})
	return builder.String(), err
}
