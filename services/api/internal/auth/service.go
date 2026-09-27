package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

type Service struct {
	cfg         config.Config
	store       *store.Store
	discoveryMu sync.Mutex
	provider    *oidc.Provider
}

func New(_ context.Context, cfg config.Config, db *store.Store) (*Service, error) {
	return &Service{cfg: cfg, store: db}, nil
}

func (s *Service) Routes(r chi.Router) {
	r.Get("/auth/google", s.login)
	r.Get("/auth/google/callback", s.callback)
	r.Post("/auth/dev", s.devLogin)
	r.With(s.Session).Post("/auth/logout", s.logout)
	r.With(s.Session).Get("/api/v1/me", s.me)
	r.With(s.Session).Get("/api/v1/organizations", s.organizations)
	r.With(s.Session).Post("/api/v1/organizations", s.createOrganization)
}

func (s *Service) devEnabled() bool { return s.cfg.Env == "development" && s.cfg.DevAuth }
func (s *Service) googleEnabled() bool {
	return s.cfg.GoogleClientID != "" && s.cfg.GoogleClientSecret != ""
}
func (s *Service) capabilities() map[string]bool {
	return map[string]bool{"google_login": s.googleEnabled(), "dev_auth": s.devEnabled(), "gemini": s.cfg.GeminiAPIKey != "", "calendar": s.googleEnabled() && s.cfg.TokenEncryptionKey != ""}
}
func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (s *Service) Session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("coach_session")
		if err != nil || len(cookie.Value) != 43 {
			httpx.Error(w, 401, "sign in to continue")
			return
		}
		var userID, csrf string
		err = s.store.Pool.QueryRow(r.Context(), `SELECT user_id::text,csrf_token FROM sessions WHERE token_hash=$1 AND expires_at>now()`, hashToken(cookie.Value)).Scan(&userID, &csrf)
		if errors.Is(err, pgx.ErrNoRows) {
			s.clearCookies(w)
			httpx.Error(w, 401, "session expired; sign in again")
			return
		}
		if err != nil {
			s.serverError(w, r, "could not verify session", err)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if !sameOrigin(r, s.cfg.PublicURL) || !validCSRF(r, csrf) {
				httpx.Error(w, 403, "request origin or CSRF token is invalid")
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		ctx := context.WithValue(WithPrincipal(r.Context(), Principal{UserID: userID}), csrfKey{}, csrf)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
func (s *Service) Organization(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := Current(r.Context())
		if p.UserID == "" {
			httpx.Error(w, 401, "sign in to continue")
			return
		}
		p.OrganizationID = chi.URLParam(r, "org")
		if !ValidID(p.OrganizationID) {
			httpx.Error(w, 400, "invalid organization ID")
			return
		}
		err := s.store.WithIdentity(r.Context(), p.OrganizationID, p.UserID, func(tx pgx.Tx) error {
			return tx.QueryRow(r.Context(), `SELECT role,permissions FROM memberships WHERE organization_id=$1 AND user_id=$2`, p.OrganizationID, p.UserID).Scan(&p.Role, &p.Permissions)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.Error(w, 403, "organization membership required")
			return
		}
		if err != nil {
			s.serverError(w, r, "could not verify organization membership", err)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
	})
}
func (s *Service) createSession(ctx context.Context, w http.ResponseWriter, r *http.Request, userID string) error {
	token, err := randomToken()
	if err != nil {
		return err
	}
	csrf, err := randomToken()
	if err != nil {
		return err
	}
	expires := time.Now().Add(7 * 24 * time.Hour)
	tx, err := s.store.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if old, err := r.Cookie("coach_session"); err == nil {
		if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE token_hash=$1`, hashToken(old.Value)); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sessions(token_hash,user_id,csrf_token,expires_at) VALUES($1,$2,$3,$4)`, hashToken(token), userID, csrf, expires); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	for name, value := range map[string]string{"coach_session": token, "coach_csrf": csrf} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: name == "coach_session", Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: 7 * 24 * 60 * 60})
	}
	return nil
}
func (s *Service) devLogin(w http.ResponseWriter, r *http.Request) {
	if !s.devEnabled() {
		httpx.Error(w, 404, "not found")
		return
	}
	if !sameOrigin(r, s.cfg.PublicURL) {
		httpx.Error(w, 403, "same-origin request required")
		return
	}
	var in struct {
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	in.Name = strings.TrimSpace(in.Name)
	address, err := mail.ParseAddress(in.Email)
	if err != nil || address.Address != in.Email || len(in.Email) > 254 || len(in.Name) < 1 || len(in.Name) > 100 {
		httpx.Error(w, 400, "provide a valid email and a name of 1–100 characters")
		return
	}
	var userID string
	err = s.store.Pool.QueryRow(r.Context(), `SELECT id::text FROM users WHERE google_subject IS NULL AND email=$1 ORDER BY created_at LIMIT 1`, in.Email).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = s.store.Pool.QueryRow(r.Context(), `INSERT INTO users(id,email,name) VALUES($1,$2,$3) RETURNING id::text`, store.NewID(), in.Email, "[Development] "+in.Name).Scan(&userID)
	}
	if err != nil {
		s.serverError(w, r, "could not create development identity", err)
		return
	}
	if err = s.createSession(r.Context(), w, r, userID); err != nil {
		s.serverError(w, r, "could not create session", err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"development": true, "message": "Development-only local identity; not a verified Google account"})
}
func (s *Service) clearCookies(w http.ResponseWriter) {
	for _, name := range []string{"coach_session", "coach_csrf"} {
		http.SetCookie(w, &http.Cookie{Name: name, Path: "/", HttpOnly: name == "coach_session", Secure: s.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	}
}
func (s *Service) logout(w http.ResponseWriter, r *http.Request) {
	cookie, _ := r.Cookie("coach_session")
	if _, err := s.store.Pool.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, hashToken(cookie.Value)); err != nil {
		s.serverError(w, r, "could not revoke session", err)
		return
	}
	s.clearCookies(w)
	httpx.JSON(w, 200, map[string]bool{"logged_out": true})
}

type organization struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	Role     string `json:"role"`
}

func (s *Service) listOrganizations(ctx context.Context, userID string) ([]organization, error) {
	items := make([]organization, 0)
	err := s.store.WithIdentity(ctx, "", userID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT o.id::text,o.name,o.timezone,m.role FROM organizations o JOIN memberships m ON m.organization_id=o.id WHERE m.user_id=$1 ORDER BY o.created_at LIMIT 100`, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item organization
			if err := rows.Scan(&item.ID, &item.Name, &item.Timezone, &item.Role); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}
func (s *Service) me(w http.ResponseWriter, r *http.Request) {
	p := Current(r.Context())
	var user struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := s.store.Pool.QueryRow(r.Context(), `SELECT id::text,name,email FROM users WHERE id=$1`, p.UserID).Scan(&user.ID, &user.Name, &user.Email); err != nil {
		s.serverError(w, r, "could not load profile", err)
		return
	}
	orgs, err := s.listOrganizations(r.Context(), p.UserID)
	if err != nil {
		s.serverError(w, r, "could not load organizations", err)
		return
	}
	csrf, _ := r.Context().Value(csrfKey{}).(string)
	httpx.JSON(w, 200, map[string]any{"user": user, "organizations": orgs, "csrf_token": csrf, "capabilities": s.capabilities()})
}
func (s *Service) organizations(w http.ResponseWriter, r *http.Request) {
	items, err := s.listOrganizations(r.Context(), Current(r.Context()).UserID)
	if err != nil {
		s.serverError(w, r, "could not load organizations", err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
}
func (s *Service) createOrganization(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Timezone string `json:"timezone"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) < 1 || len(in.Name) > 120 {
		httpx.Error(w, 400, "organization name must be 1–120 characters")
		return
	}
	if _, err := time.LoadLocation(in.Timezone); err != nil || in.Timezone == "" {
		httpx.Error(w, 400, "use a valid IANA timezone")
		return
	}
	p := Current(r.Context())
	org := organization{ID: store.NewID(), Name: in.Name, Timezone: in.Timezone, Role: "OWNER"}
	err := s.store.WithIdentity(r.Context(), org.ID, p.UserID, func(tx pgx.Tx) error {
		if _, err := tx.Exec(r.Context(), `INSERT INTO organizations(id,name,timezone) VALUES($1,$2,$3)`, org.ID, org.Name, org.Timezone); err != nil {
			return err
		}
		_, err := tx.Exec(r.Context(), `INSERT INTO memberships(organization_id,user_id,role) VALUES($1,$2,'OWNER')`, org.ID, p.UserID)
		return err
	})
	if err != nil {
		s.serverError(w, r, "could not create organization", err)
		return
	}
	httpx.JSON(w, 201, org)
}

// serverError keeps the user-facing message generic while recording the cause for operators.
func (s *Service) serverError(w http.ResponseWriter, r *http.Request, message string, err error) {
	slog.ErrorContext(r.Context(), "auth request failed", "path", r.URL.Path, "message", message, "error", err.Error())
	httpx.Error(w, http.StatusServiceUnavailable, message)
}
