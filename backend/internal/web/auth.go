package web

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/auth"
)

const flowTTL = 10 * time.Minute

// oidcCache holt die Discovery-Daten erst bei der ersten Anmeldung.
type oidcCache struct {
	mu       sync.Mutex
	provider *oidc.Provider
}

func (s *Server) provider(ctx context.Context) (*oidc.Provider, *oauth2.Config, error) {
	s.oidc.mu.Lock()
	defer s.oidc.mu.Unlock()
	if s.oidc.provider == nil {
		// Eigener Kontext: der Provider behält ihn für spätere Schlüsselabrufe
		p, err := oidc.NewProvider(context.WithoutCancel(ctx), s.App.Cfg.OIDCIssuer)
		if err != nil {
			return nil, nil, err
		}
		s.oidc.provider = p
	}
	return s.oidc.provider, &oauth2.Config{
		ClientID: s.App.Cfg.GoogleClientID, ClientSecret: s.App.Cfg.GoogleClientSecret,
		Endpoint: s.oidc.provider.Endpoint(), RedirectURL: s.App.Cfg.AdminBaseURL + "/auth/google/callback",
		Scopes: []string{oidc.ScopeOpenID, "email"},
	}, nil
}

// flow ist der signierte Zwischenstand einer OAuth-Anmeldung (im Cookie).
type flow struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	Invite   string `json:"invite,omitempty"` // Hash des Einladungs-Tokens
	jwt.RegisteredClaims
}

func (s *Server) loginFailed(w http.ResponseWriter, r *http.Request, reason string) {
	http.Redirect(w, r, "/login/?fehler="+reason, http.StatusFound)
}

func (s *Server) startOAuth(w http.ResponseWriter, r *http.Request, inviteHash string) {
	w.Header().Set("Cache-Control", "no-store")
	_, cfg, err := s.provider(r.Context())
	if err != nil {
		s.App.Log.Error("OIDC-Discovery fehlgeschlagen", "error", err)
		s.loginFailed(w, r, "dienst")
		return
	}
	f := flow{Verifier: oauth2.GenerateVerifier(), Invite: inviteHash, RegisteredClaims: jwt.RegisteredClaims{
		Audience: jwt.ClaimStrings{"oauth"}, ExpiresAt: jwt.NewNumericDate(s.App.Now().Add(flowTTL))}}
	if f.State, err = auth.RandomToken(); err == nil {
		f.Nonce, err = auth.RandomToken()
	}
	var signed string
	if err == nil {
		signed, err = jwt.NewWithClaims(jwt.SigningMethodHS256, f).SignedString(s.App.Cfg.JWTSecret)
	}
	if err != nil {
		s.serverError(w, "Anmeldung vorbereiten", err)
		return
	}
	setCookie(w, flowCookie, signed, int(flowTTL.Seconds()))
	http.Redirect(w, r, cfg.AuthCodeURL(f.State, oidc.Nonce(f.Nonce), oauth2.S256ChallengeOption(f.Verifier),
		oauth2.SetAuthURLParam("prompt", "select_account")), http.StatusFound)
}

func (s *Server) googleLogin(w http.ResponseWriter, r *http.Request) {
	if !s.loginRate.Allow(s.clientKey(r)) {
		s.loginFailed(w, r, "limit")
		return
	}
	s.startOAuth(w, r, "")
}

// invite prüft den Link und startet direkt die Google-Anmeldung. Verbraucht wird erst nach Erfolg.
func (s *Server) invite(w http.ResponseWriter, r *http.Request) {
	if !s.invitationClicks.Allow(s.clientKey(r)) {
		s.loginFailed(w, r, "limit")
		return
	}
	hash := auth.HashToken(r.PathValue("token"))
	ok, err := s.App.Invites.Valid(hash)
	if err != nil {
		s.serverError(w, "Einladung prüfen", err)
		return
	}
	if !ok {
		s.loginFailed(w, r, "einladung")
		return
	}
	s.startOAuth(w, r, hash)
}

func (s *Server) googleCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.loginRate.Allow(s.clientKey(r)) {
		s.loginFailed(w, r, "limit")
		return
	}
	c, err := r.Cookie(flowCookie)
	if err != nil {
		s.loginFailed(w, r, "anmeldung")
		return
	}
	setCookie(w, flowCookie, "", -1)
	var f flow
	_, err = jwt.ParseWithClaims(c.Value, &f, func(*jwt.Token) (any, error) { return s.App.Cfg.JWTSecret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithAudience("oauth"), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.App.Now))
	if err != nil || f.State == "" || subtle.ConstantTimeCompare([]byte(f.State), []byte(r.URL.Query().Get("state"))) != 1 {
		s.loginFailed(w, r, "anmeldung")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	email, err := s.exchange(ctx, r.URL.Query().Get("code"), f)
	if err != nil {
		s.App.Log.Warn("OIDC-Anmeldung abgelehnt", "error", err.Error())
		s.loginFailed(w, r, "anmeldung")
		return
	}
	var adminID int64
	if f.Invite != "" {
		adminID, err = s.App.Invites.Redeem(f.Invite, email)
	} else {
		adminID, err = s.App.Invites.Login(email)
	}
	switch {
	case errors.Is(err, auth.ErrEmailMismatch), errors.Is(err, auth.ErrNotAdmin), errors.Is(err, auth.ErrInviteInvalid):
		// Neutrale Meldung: verrät nicht, ob die Adresse bekannt ist
		s.loginFailed(w, r, "abgelehnt")
		return
	case err != nil:
		s.serverError(w, "Anmeldung", err)
		return
	}
	s.startSession(w, auth.RoleAdmin, adminID, func() {
		http.Redirect(w, r, s.App.Cfg.AdminBaseURL+"/dashboard/", http.StatusFound)
	})
}

// exchange tauscht den Code (mit PKCE) und prüft das ID-Token samt Nonce.
func (s *Server) exchange(ctx context.Context, code string, f flow) (string, error) {
	provider, cfg, err := s.provider(ctx)
	if err != nil {
		return "", err
	}
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(f.Verifier))
	if err != nil {
		return "", errors.New("Code-Tausch fehlgeschlagen")
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok {
		return "", errors.New("kein ID-Token")
	}
	id, err := provider.Verifier(&oidc.Config{ClientID: s.App.Cfg.GoogleClientID, Now: s.App.Now}).Verify(ctx, raw)
	if err != nil {
		return "", errors.New("ID-Token ungültig")
	}
	if id.Nonce != f.Nonce {
		return "", errors.New("Nonce passt nicht")
	}
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	if err := id.Claims(&claims); err != nil || claims.Email == "" || !claims.Verified {
		return "", errors.New("keine bestätigte E-Mail-Adresse")
	}
	return claims.Email, nil
}

func (s *Server) startSession(w http.ResponseWriter, role string, adminID int64, done func()) {
	token, exp, err := s.App.Sessions.Create(role, adminID)
	if err != nil {
		s.serverError(w, "Sitzung anlegen", err)
		return
	}
	setCookie(w, sessionCookie, token, int(exp.Sub(s.App.Now()).Seconds()))
	done()
}

// passwordLogin ist nur für den first admin.
func (s *Server) passwordLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	key := s.clientKey(r)
	if wait := s.backoff.Wait(key); wait > 0 || !s.loginRate.Allow(key) {
		w.Header().Set("Retry-After", strconv.Itoa(max(int(wait.Seconds()), 60)))
		fail(w, http.StatusTooManyRequests, "Zu viele Versuche. Bitte später erneut.")
		return
	}
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ok, err := auth.VerifyPassword(s.App.Cfg.FirstAdminHash, in.Password)
	if err != nil {
		s.serverError(w, "Passwortprüfung", err)
		return
	}
	// Benutzername erst nach dem Hash prüfen: gleiche Antwortzeit
	if subtle.ConstantTimeCompare([]byte(in.Username), []byte(s.App.Cfg.FirstAdminUser)) != 1 || !ok {
		s.backoff.Fail(key)
		s.App.Log.Warn("Fehlgeschlagene Anmeldung (first admin)")
		fail(w, http.StatusUnauthorized, "Anmeldung fehlgeschlagen")
		return
	}
	s.backoff.Reset(key)
	s.startSession(w, auth.RoleFirstAdmin, 0, func() { reply(w, http.StatusOK, map[string]string{"role": auth.RoleFirstAdmin}) })
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if sess, _, err := s.App.Sessions.Refresh(c.Value); err == nil {
			if err := s.App.Sessions.Revoke(sess.ID); err != nil {
				s.serverError(w, "Abmelden", err)
				return
			}
		}
	}
	setCookie(w, sessionCookie, "", -1)
	reply(w, http.StatusOK, map[string]bool{"success": true})
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request, sess auth.Session) {
	reply(w, http.StatusOK, map[string]string{"role": sess.Role, "email": sess.Email})
}
