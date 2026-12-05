package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/football-coach-ai/api/internal/httpx"
	"github.com/football-coach-ai/api/internal/store"
)

// Provider is discovered lazily so an unconfigured or offline deployment still boots.
func (s *Service) Provider(ctx context.Context) (*oidc.Provider, error) {
	s.discoveryMu.Lock()
	defer s.discoveryMu.Unlock()
	if s.provider != nil {
		return s.provider, nil
	}
	discovery, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	provider, err := oidc.NewProvider(discovery, "https://accounts.google.com")
	if err != nil {
		return nil, fmt.Errorf("Google OpenID discovery failed: %w", err)
	}
	s.provider = provider
	return provider, nil
}

func (s *Service) OAuthConfig(provider *oidc.Provider, callbackPath string, scopes []string) *oauth2.Config {
	return &oauth2.Config{
		ClientID:     s.cfg.GoogleClientID,
		ClientSecret: s.cfg.GoogleClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  s.cfg.PublicURL + callbackPath,
		Scopes:       scopes,
	}
}

// SaveState persists one single-use authorization request. The nonce and PKCE verifier
// never reach the browser, so a replayed or injected callback cannot complete a sign-in.
func (s *Service) SaveState(ctx context.Context, purpose, state, nonce, verifier, userID, orgID string) error {
	_, err := s.store.Pool.Exec(ctx,
		`INSERT INTO oauth_states(state_hash,nonce,verifier,user_id,organization_id,purpose,expires_at)
		 VALUES($1,$2,$3,NULLIF($4,'')::uuid,NULLIF($5,'')::uuid,$6,now()+interval '15 minutes')`,
		hashToken(state), nonce, verifier, userID, orgID, purpose)
	return err
}

type AuthState struct{ Nonce, Verifier, UserID, OrganizationID string }

func (s *Service) ConsumeState(ctx context.Context, purpose, state string) (AuthState, error) {
	var result AuthState
	var user, org *string
	err := s.store.Pool.QueryRow(ctx,
		`DELETE FROM oauth_states WHERE state_hash=$1 AND purpose=$2 AND expires_at>now()
		 RETURNING nonce,verifier,user_id::text,organization_id::text`, hashToken(state), purpose).
		Scan(&result.Nonce, &result.Verifier, &user, &org)
	if err != nil {
		return result, err
	}
	if user != nil {
		result.UserID = *user
	}
	if org != nil {
		result.OrganizationID = *org
	}
	return result, nil
}

// failRedirect sends the browser back to the sign-in screen with a stable code (never free
// text, which a crafted link could use to show any message) and logs the cause for operators.
func (s *Service) failRedirect(w http.ResponseWriter, r *http.Request, code string, cause error) {
	FailRedirect(w, r, s.cfg.PublicURL+"/", QueryAuthError, "auth.sign_in_failed", code, cause)
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	if !s.googleEnabled() {
		s.failRedirect(w, r, RedirectNotConfigured, nil)
		return
	}
	provider, err := s.Provider(r.Context())
	if err != nil {
		s.failRedirect(w, r, RedirectUnavailable, err)
		return
	}
	state, err := randomToken()
	if err == nil {
		var nonce string
		nonce, err = randomToken()
		if err == nil {
			verifier := oauth2.GenerateVerifier()
			if err = s.SaveState(r.Context(), "login", state, nonce, verifier, "", ""); err == nil {
				config := s.OAuthConfig(provider, "/auth/google/callback", []string{oidc.ScopeOpenID, "email", "profile"})
				http.Redirect(w, r, config.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier), oauth2.AccessTypeOnline), http.StatusSeeOther)
				return
			}
		}
	}
	s.failRedirect(w, r, RedirectServerError, err)
}

func (s *Service) callback(w http.ResponseWriter, r *http.Request) {
	if !s.googleEnabled() {
		s.failRedirect(w, r, RedirectNotConfigured, nil)
		return
	}
	if failure := r.URL.Query().Get("error"); failure != "" {
		code, cause := ProviderFailure(failure)
		s.failRedirect(w, r, code, cause)
		return
	}
	code, state := r.URL.Query().Get("code"), r.URL.Query().Get("state")
	if code == "" || state == "" {
		s.failRedirect(w, r, RedirectIncomplete, nil)
		return
	}
	saved, err := s.ConsumeState(r.Context(), "login", state)
	if errors.Is(err, pgx.ErrNoRows) {
		s.failRedirect(w, r, RedirectExpired, nil)
		return
	}
	if err != nil {
		s.failRedirect(w, r, RedirectServerError, err)
		return
	}
	provider, err := s.Provider(r.Context())
	if err != nil {
		s.failRedirect(w, r, RedirectUnavailable, err)
		return
	}
	config := s.OAuthConfig(provider, "/auth/google/callback", []string{oidc.ScopeOpenID, "email", "profile"})
	token, err := config.Exchange(r.Context(), code, oauth2.VerifierOption(saved.Verifier))
	if err != nil {
		s.failRedirect(w, r, RedirectExchangeFailed, err)
		return
	}
	rawID, _ := token.Extra("id_token").(string)
	if rawID == "" {
		s.failRedirect(w, r, RedirectIdentityInvalid, errors.New("token response carried no id_token"))
		return
	}
	idToken, err := provider.Verifier(&oidc.Config{ClientID: s.cfg.GoogleClientID}).Verify(r.Context(), rawID)
	if err != nil {
		s.failRedirect(w, r, RedirectIdentityInvalid, err)
		return
	}
	if idToken.Nonce != saved.Nonce {
		s.failRedirect(w, r, RedirectIdentityInvalid, errors.New("id_token nonce does not match the sign-in request"))
		return
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := idToken.Claims(&claims); err != nil || idToken.Subject == "" {
		if err == nil {
			err = errors.New("id_token has no subject")
		}
		s.failRedirect(w, r, RedirectIdentityInvalid, err)
		return
	}
	name := claims.Name
	if name == "" {
		name = claims.Email
	}
	// Identity is the verified issuer/subject pair; the email is profile data that may change.
	var userID string
	err = s.store.Pool.QueryRow(r.Context(),
		`INSERT INTO users(id,google_subject,email,name) VALUES($1,$2,$3,$4)
		 ON CONFLICT(google_subject) DO UPDATE SET email=EXCLUDED.email,name=EXCLUDED.name
		 RETURNING id::text`, store.NewID(), idToken.Subject, claims.Email, name).Scan(&userID)
	if err != nil {
		s.failRedirect(w, r, RedirectServerError, err)
		return
	}
	if err := s.createSession(r.Context(), w, r, userID); err != nil {
		s.failRedirect(w, r, RedirectServerError, err)
		return
	}
	http.Redirect(w, r, s.cfg.PublicURL+"/", http.StatusSeeOther)
}

// Status is public: it tells the sign-in screen which providers this deployment can actually use.
func (s *Service) Status(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, 200, map[string]any{"capabilities": s.capabilities()})
}
