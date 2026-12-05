package ai

import (
	"context"

	"github.com/jackc/pgx/v5"
	"google.golang.org/genai"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/auth"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/football-coach-ai/api/internal/rag"
)

// CodeBudgetExhausted marks the organization's daily AI budget, as opposed to the per-client
// request limiter.
const CodeBudgetExhausted = "ai_budget_exhausted"

// ErrBudget is returned when the organization has spent its daily AI request budget.
var ErrBudget = apperr.Coded(apperr.KindRateLimited, CodeBudgetExhausted, messages.AIBudget)

// Assistant gives other domain packages (curriculum, matches, analytics) the same model,
// budget and retrieval rules the chat uses, without reaching into the chat's internals.
type Assistant struct{ s *Service }

func (s *Service) Assistant() *Assistant { return &Assistant{s: s} }

// Available reports whether a Gemini key is configured.
func (a *Assistant) Available() bool { return a != nil && a.s.gemini.Available() }

// Generate checks the organization's daily budget, asks the model for schema-constrained JSON
// and records the usage. The caller still validates the football rules before storing anything.
// A model failure comes back as an upstream apperr.Error whose message is safe to show and whose
// cause keeps the provider's error for the log; ErrUnconfigured and ErrBudget keep their identity.
func (a *Assistant) Generate(ctx context.Context, p auth.Principal, system, prompt string, schema *genai.Schema, out any) error {
	if !a.Available() {
		return ErrUnconfigured
	}
	scoped := auth.WithPrincipal(ctx, p)
	if err := a.s.store.WithIdentity(scoped, p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
		return a.s.checkBudget(scoped, tx)
	}); err != nil {
		return err
	}
	usage, err := a.s.gemini.GenerateJSON(ctx, system, prompt, schema, out)
	if usage.Model != "" {
		a.s.recordUsage(ctx, p, []Usage{usage})
	}
	if err != nil {
		return modelFailure(err)
	}
	return nil
}

// Search runs the same hybrid, reauthorized retrieval the chat uses over the organization's
// library and the global library.
func (a *Assistant) Search(ctx context.Context, orgID, query string, limit int) ([]rag.Citation, error) {
	citations, _, err := a.s.retriever.Search(ctx, orgID, query, limit)
	return citations, err
}

// Reauthorize resolves model-supplied source identifiers against PostgreSQL, dropping any the
// organization cannot read or that belong to an inactive document version.
func (a *Assistant) Reauthorize(ctx context.Context, orgID string, ids []string) ([]rag.Citation, error) {
	return a.s.retriever.Reauthorize(ctx, orgID, ids)
}

// ToolScope is the authority a registered chat tool runs under. The organization, user and
// team come from the authenticated request, never from model arguments.
type ToolScope struct {
	Principal auth.Principal
	TeamID    string
	query     func(ctx context.Context, fn func(tx pgx.Tx) error) error
}

// Query runs fn in a tenant transaction after confirming the caller may read the active team.
func (s ToolScope) Query(ctx context.Context, fn func(tx pgx.Tx) error) error {
	return s.query(ctx, fn)
}

// Tool is a read-only chat tool contributed by another domain package.
type Tool struct {
	Name        string
	Description string
	Parameters  *genai.Schema
	Run         func(ctx context.Context, scope ToolScope, args map[string]any) (map[string]any, error)
}

// RegisterTools adds read-only tools to the chat. It is called once at startup; a duplicate
// name is a programming error, so it panics rather than silently shadowing a tool.
func (s *Service) RegisterTools(tools ...Tool) {
	for _, item := range tools {
		for _, existing := range s.tools {
			if existing.name == item.Name {
				panic("duplicate AI tool: " + item.Name)
			}
		}
		registered := item
		s.tools = append(s.tools, tool{
			name: registered.Name, description: registered.Description, category: "READ", parameters: registered.Parameters,
			run: func(ctx context.Context, tc *toolContext, args map[string]any) (any, error) {
				return registered.Run(ctx, ToolScope{Principal: tc.principal, TeamID: tc.teamID, query: tc.query}, args)
			},
		})
	}
}

// IntArg reads an integer tool argument, clamped to [1, high], with a fallback when absent.
func IntArg(args map[string]any, key string, fallback, high int) int {
	return clamp(args, key, fallback, high)
}

// Rows converts query rows into JSON-friendly maps for tool results.
func Rows(rows pgx.Rows) ([]map[string]any, error) { return rowsToMaps(rows) }

// IntegerSchema is a documented integer parameter for tool declarations.
func IntegerSchema(description string) *genai.Schema { return numberSchema(description) }
