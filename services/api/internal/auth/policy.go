package auth

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/logx"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/jackc/pgx/v5"
)

type Principal struct {
	UserID         string
	OrganizationID string
	Role           string
	Permissions    []string
}

type principalKey struct{}
type csrfKey struct{}

// WithPrincipal also names the organization and user on every log line written for the request.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(logx.WithIdentity(ctx, p.OrganizationID, p.UserID), principalKey{}, p)
}
func Current(ctx context.Context) Principal {
	p, _ := ctx.Value(principalKey{}).(Principal)
	return p
}

var ErrForbidden = apperr.Coded(apperr.KindForbidden, CodeTeamForbidden, messages.TeamForbidden)

var rolePermissions = map[string][]string{
	"OWNER":              {"team:read", "team:write", "training:write", "training:approve", "calendar:write", "knowledge:write", "ai:use", "membership:write", "academy:write", "equipment:write", "match:write"},
	"ACADEMY_ADMIN":      {"team:read", "team:write", "training:write", "training:approve", "calendar:write", "knowledge:write", "ai:use", "membership:write", "academy:write", "equipment:write", "match:write"},
	"TECHNICAL_DIRECTOR": {"team:read", "team:write", "training:write", "training:approve", "calendar:write", "knowledge:write", "ai:use", "academy:write", "equipment:write", "match:write"},
	"HEAD_COACH":         {"team:read", "team:write", "training:write", "training:approve", "calendar:write", "ai:use", "match:write"},
	"ASSISTANT_COACH":    {"team:read", "training:write", "ai:use", "match:write"},
	"ANALYST":            {"team:read", "ai:use", "match:write"},
	"STRENGTH_COACH":     {"team:read", "training:write", "ai:use"},
	"TEAM_MANAGER":       {"team:read", "calendar:write", "equipment:write"},
	"PLAYER":             {},
	"PARENT":             {},
}

// Explicit membership permissions replace role defaults, not augment them.
// PLAYER/PARENT never gain staff-domain access through permission overrides.
func HasPermission(p Principal, permission string) bool {
	if p.UserID == "" || p.OrganizationID == "" || p.Role == "PLAYER" || p.Role == "PARENT" {
		return false
	}
	defaults, known := rolePermissions[p.Role]
	if !known {
		return false
	}
	permissions := p.Permissions
	if len(permissions) == 0 {
		permissions = defaults
	}
	for _, allowed := range permissions {
		if allowed == permission {
			return true
		}
	}
	return false
}

func Require(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !HasPermission(Current(r.Context()), permission) {
				// The permission key is for the operator's log, not the coach's screen.
				httpx.Fail(w, r, apperr.WrapCoded(apperr.KindForbidden, CodePermissionDenied, messages.PermissionDenied,
					fmt.Errorf("missing permission %s", permission)))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func AllTeams(p Principal) bool {
	return p.Role == "OWNER" || p.Role == "ACADEMY_ADMIN" || p.Role == "TECHNICAL_DIRECTOR"
}

// KnownRole and KnownPermission bound what an administrator may store, so a typo cannot
// silently create a membership that no policy recognises.
func KnownRole(role string) bool { _, known := rolePermissions[role]; return known }

func KnownPermission(permission string) bool {
	for _, defaults := range rolePermissions {
		for _, candidate := range defaults {
			if candidate == permission {
				return true
			}
		}
	}
	return false
}

func DefaultPermissions(role string) []string { return rolePermissions[role] }

func CheckTeam(ctx context.Context, tx pgx.Tx, teamID string) error {
	p := Current(ctx)
	if !ValidID(teamID) || p.OrganizationID == "" || p.UserID == "" || p.Role == "PLAYER" || p.Role == "PARENT" {
		return ErrForbidden
	}
	if _, known := rolePermissions[p.Role]; !known {
		return ErrForbidden
	}
	var allowed bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM teams t WHERE t.organization_id=$1 AND t.id=$2 AND ($3 OR EXISTS (SELECT 1 FROM team_assignments a WHERE a.organization_id=t.organization_id AND a.team_id=t.id AND a.user_id=$4)))`, p.OrganizationID, teamID, AllTeams(p), p.UserID).Scan(&allowed)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrForbidden
	}
	return nil
}

func ValidID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return s != "00000000-0000-0000-0000-000000000000"
}

func sameOrigin(r *http.Request, publicURL string) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	source, err := url.Parse(origin)
	if err != nil || source.Host == "" || source.User != nil {
		return false
	}
	target, err := url.Parse(publicURL)
	return err == nil && source.Scheme == target.Scheme && strings.EqualFold(source.Host, target.Host)
}

func validCSRF(r *http.Request, expected string) bool {
	cookie, err := r.Cookie("coach_csrf")
	if err != nil || expected == "" {
		return false
	}
	supplied := r.Header.Get("X-CSRF-Token")
	return subtle.ConstantTimeCompare([]byte(expected), []byte(supplied)) == 1 && subtle.ConstantTimeCompare([]byte(expected), []byte(cookie.Value)) == 1
}
