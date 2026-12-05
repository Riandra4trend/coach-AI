package ai

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/rag"
	"github.com/football-coach-ai/api/internal/store"
)

// toolContext carries the authority a tool runs under. The model supplies arguments,
// never identity: the organization, user and team come from the authenticated request.
type toolContext struct {
	service        *Service
	principal      auth.Principal
	teamID         string
	conversationID string
	citations      []rag.Citation
	seen           map[string]bool
	seenTools      []string
}

type tool struct {
	name        string
	description string
	category    string
	parameters  *genai.Schema
	run         func(ctx context.Context, tc *toolContext, args map[string]any) (any, error)
}

func numberSchema(description string) *genai.Schema {
	return &genai.Schema{Type: genai.TypeInteger, Description: description}
}

func clamp(args map[string]any, key string, fallback, high int) int {
	value, ok := args[key].(float64)
	if !ok {
		return fallback
	}
	result := int(value)
	if result < 1 {
		return 1
	}
	if result > high {
		return high
	}
	return result
}

func (tc *toolContext) query(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return tc.service.store.WithIdentity(ctx, tc.principal.OrganizationID, tc.principal.UserID, func(tx pgx.Tx) error {
		if err := auth.CheckTeam(ctx, tx, tc.teamID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func rowsToMaps(rows pgx.Rows) ([]map[string]any, error) {
	defer rows.Close()
	fields := rows.FieldDescriptions()
	items := make([]map[string]any, 0)
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		item := make(map[string]any, len(fields))
		for index, field := range fields {
			value := values[index]
			if stamp, ok := value.(time.Time); ok {
				value = stamp.Format(time.RFC3339)
			}
			item[string(field.Name)] = value
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) toolset() []tool {
	return []tool{
		{
			name:        "get_team_profile",
			description: "The active team's age group, level, playing philosophy, formation, usual training days, session length and current squad availability.",
			category:    "READ",
			parameters:  &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{}},
			run: func(ctx context.Context, tc *toolContext, _ map[string]any) (any, error) {
				result := map[string]any{}
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT name,age_group,level,season,formation,philosophy,training_days,duration_minutes
					 FROM teams WHERE organization_id=$1 AND id=$2`, tc.principal.OrganizationID, tc.teamID)
					if err != nil {
						return err
					}
					items, err := rowsToMaps(rows)
					if err != nil || len(items) == 0 {
						return err
					}
					result = items[0]
					squad, err := tx.Query(ctx, `SELECT status,count(*)::int AS players FROM players
					 WHERE organization_id=$1 AND team_id=$2 GROUP BY status`, tc.principal.OrganizationID, tc.teamID)
					if err != nil {
						return err
					}
					availability, err := rowsToMaps(squad)
					if err != nil {
						return err
					}
					result["squad_availability"] = availability
					return nil
				})
				return result, err
			},
		},
		{
			name:        "get_recent_training",
			description: "Recent training sessions for the active team with objective, training load, status and date. Use this before recommending what to train next.",
			category:    "READ",
			parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"limit": numberSchema("How many sessions to return, 1 to 20. Default 8."),
			}},
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				var items []map[string]any
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT title,primary_objective,training_load,player_count,status,origin,created_at
					 FROM training_sessions WHERE organization_id=$1 AND team_id=$2 ORDER BY created_at DESC LIMIT $3`,
						tc.principal.OrganizationID, tc.teamID, clamp(args, "limit", 8, 20))
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"sessions": items}, err
			},
		},
		{
			name:        "get_training_focus_distribution",
			description: "How often each primary objective was trained recently, to check whether the programme is balanced.",
			category:    "READ",
			parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"days": numberSchema("Window in days, 7 to 120. Default 30."),
			}},
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				var items []map[string]any
				days := clamp(args, "days", 30, 120)
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT primary_objective,count(*)::int AS sessions FROM training_sessions
					 WHERE organization_id=$1 AND team_id=$2 AND created_at>now()-make_interval(days=>$3)
					 GROUP BY primary_objective ORDER BY sessions DESC LIMIT 20`, tc.principal.OrganizationID, tc.teamID, days)
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"window_days": days, "objectives": items}, err
			},
		},
		{
			name:        "get_upcoming_schedule",
			description: "Confirmed calendar events for the active team in the near future, including matches and planned training.",
			category:    "READ",
			parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"days": numberSchema("How many days ahead to look, 1 to 90. Default 14."),
			}},
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				var items []map[string]any
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT title,event_type,starts_at,ends_at,timezone,location FROM calendar_events
					 WHERE organization_id=$1 AND team_id=$2 AND status<>'CANCELLED' AND starts_at<now()+make_interval(days=>$3)
					  AND ends_at>now() ORDER BY starts_at LIMIT 40`, tc.principal.OrganizationID, tc.teamID, clamp(args, "days", 14, 90))
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"events": items}, err
			},
		},
		{
			name:        "get_recent_matches",
			description: "Recorded match results and team statistics such as shots, possession, turnovers and final third entries.",
			category:    "READ",
			parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"limit": numberSchema("How many matches to return, 1 to 10. Default 5."),
			}},
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				var items []map[string]any
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT opponent,competition,match_type,starts_at,score_for,score_against,formation,
					 possession,shots,shots_on_target,passes,passes_completed,progressive_passes,final_third_entries,turnovers,
					 recoveries,duels_won,notes FROM matches WHERE organization_id=$1 AND team_id=$2 AND starts_at<=now()
					 ORDER BY starts_at DESC LIMIT $3`, tc.principal.OrganizationID, tc.teamID, clamp(args, "limit", 5, 10))
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"matches": items}, err
			},
		},
		{
			name:        "get_player_list",
			description: "The active team's squad with position, dominant foot, shirt number and availability status.",
			category:    "READ",
			parameters:  &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{}},
			run: func(ctx context.Context, tc *toolContext, _ map[string]any) (any, error) {
				var items []map[string]any
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT first_name,last_name,position,dominant_foot,shirt_number,status,
					 date_part('year',age(date_of_birth))::int AS age FROM players
					 WHERE organization_id=$1 AND team_id=$2 ORDER BY shirt_number NULLS LAST,first_name LIMIT 60`,
						tc.principal.OrganizationID, tc.teamID)
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"players": items}, err
			},
		},
		{
			name:        "get_recent_observations",
			description: "Coach observations recorded for this team, which often explain problems that statistics do not show.",
			category:    "READ",
			parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"limit": numberSchema("How many observations to return, 1 to 20. Default 10."),
			}},
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				var items []map[string]any
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT category,observation,severity,tags,created_at FROM coach_observations
					 WHERE organization_id=$1 AND team_id=$2 ORDER BY created_at DESC LIMIT $3`,
						tc.principal.OrganizationID, tc.teamID, clamp(args, "limit", 10, 20))
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"observations": items}, err
			},
		},
		{
			name:        "get_training_feedback",
			description: "What actually happened in delivered sessions: attendance, real duration, perceived exertion and whether the objective was met.",
			category:    "READ",
			parameters: &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{
				"limit": numberSchema("How many feedback records to return, 1 to 20. Default 8."),
			}},
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				var items []map[string]any
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT s.title,f.attendance,f.actual_duration,f.rpe,f.objective_achieved,f.notes,f.created_at
					 FROM training_feedback f JOIN training_sessions s ON s.id=f.training_id
					 WHERE f.organization_id=$1 AND s.team_id=$2 ORDER BY f.created_at DESC LIMIT $3`,
						tc.principal.OrganizationID, tc.teamID, clamp(args, "limit", 8, 20))
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"feedback": items}, err
			},
		},
		{
			name:        "get_equipment_inventory",
			description: "Equipment the academy actually owns, with quantities, so a session can be planned against real resources.",
			category:    "READ",
			parameters:  &genai.Schema{Type: genai.TypeObject, Properties: map[string]*genai.Schema{}},
			run: func(ctx context.Context, tc *toolContext, _ map[string]any) (any, error) {
				var items []map[string]any
				err := tc.query(ctx, func(tx pgx.Tx) error {
					rows, err := tx.Query(ctx, `SELECT name,sum(quantity)::int AS quantity FROM equipment_inventory
					 WHERE organization_id=$1 AND condition<>'BROKEN' GROUP BY name ORDER BY name LIMIT 100`, tc.principal.OrganizationID)
					if err != nil {
						return err
					}
					items, err = rowsToMaps(rows)
					return err
				})
				return map[string]any{"equipment": items}, err
			},
		},
		{
			name:        "search_knowledge_base",
			description: "Search the coaching knowledge library (curricula, methodology and research uploaded to this platform). Returns excerpts with source identifiers that may be cited.",
			category:    "READ",
			parameters: &genai.Schema{Type: genai.TypeObject,
				Properties: map[string]*genai.Schema{
					"query": {Type: genai.TypeString, Description: "What to look up, in the language of the documents."},
				},
				Required: []string{"query"},
			},
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				query, _ := args["query"].(string)
				if strings.TrimSpace(query) == "" {
					return nil, apperr.New(apperr.KindValidation, "provide a search query")
				}
				citations, mode, err := tc.service.retriever.Search(ctx, tc.principal.OrganizationID, query, 6)
				if err != nil {
					return nil, err
				}
				results := make([]map[string]any, 0, len(citations))
				for _, citation := range citations {
					tc.addCitation(citation)
					results = append(results, map[string]any{
						"source_id": citation.ID, "document": citation.Title, "section": citation.Section,
						"page": citation.Page, "excerpt": citation.Excerpt, "scope": citation.Scope,
					})
				}
				if len(results) == 0 {
					return map[string]any{"mode": mode, "results": results,
						"note": "No coaching documents in this library match. Say so instead of inventing a source."}, nil
				}
				return map[string]any{"mode": mode, "results": results}, nil
			},
		},
	}
}

func (tc *toolContext) addCitation(citation rag.Citation) {
	if tc.seen == nil {
		tc.seen = map[string]bool{}
	}
	if tc.seen[citation.ID] {
		return
	}
	tc.seen[citation.ID] = true
	tc.citations = append(tc.citations, citation)
}

func declarations(tools []tool) []*genai.Tool {
	functions := make([]*genai.FunctionDeclaration, 0, len(tools))
	for _, item := range tools {
		functions = append(functions, &genai.FunctionDeclaration{
			Name: item.name, Description: item.description, Parameters: item.parameters,
		})
	}
	return []*genai.Tool{{FunctionDeclarations: functions}}
}

// execute runs one model-requested tool under the caller's authority and records it.
// An unknown name or a failing tool returns an error to the model rather than aborting
// the conversation, so the assistant can explain what it could not read.
func (s *Service) execute(ctx context.Context, tc *toolContext, name string, args map[string]any) map[string]any {
	var chosen *tool
	for index := range s.tools {
		if s.tools[index].name == name {
			chosen = &s.tools[index]
			break
		}
	}
	if chosen == nil {
		return map[string]any{"error": "unknown tool: " + name}
	}
	tc.seenTools = append(tc.seenTools, name)
	result, err := chosen.run(ctx, tc, args)
	status, payload := "OK", map[string]any{}
	if err != nil {
		// The model may repeat what it is told, so it hears a safe sentence; the cause is logged.
		slog.WarnContext(ctx, "ai.tool_failed", "tool", name, logx.KeyError, err)
		status = "FAILED"
		payload = map[string]any{"error": apperr.MessageOf(err, messages.ToolFailed)}
		result = payload
	} else if typed, ok := result.(map[string]any); ok {
		payload = typed
	}
	s.recordToolCall(ctx, tc, chosen, args, payload, status)
	return payload
}

func (s *Service) recordToolCall(ctx context.Context, tc *toolContext, chosen *tool, args map[string]any, result map[string]any, status string) {
	rawArgs, err := json.Marshal(args)
	if err != nil {
		return
	}
	// Results can be large; the audit keeps their shape, not a duplicate of the data.
	summary := map[string]any{"status": status, "keys": keysOf(result)}
	if message, ok := result["error"]; ok {
		summary["error"] = message
	}
	rawResult, err := json.Marshal(summary)
	if err != nil {
		return
	}
	err = s.store.WithIdentity(ctx, tc.principal.OrganizationID, tc.principal.UserID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO tool_calls(id,organization_id,conversation_id,actor_id,name,category,arguments,result,status)
		 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, store.NewID(), tc.principal.OrganizationID, tc.conversationID,
			tc.principal.UserID, chosen.name, chosen.category, rawArgs, rawResult, status)
		return err
	})
	if err != nil {
		slog.WarnContext(ctx, "ai.tool_call_not_recorded", "tool", chosen.name, logx.KeyError, err)
	}
}

func keysOf(value map[string]any) []string {
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	return keys
}
