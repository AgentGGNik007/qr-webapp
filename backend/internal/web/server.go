// Package web stellt HTTP-Routen für die öffentliche und die Admin-Domain bereit.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/app"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/auth"
)

const (
	sessionCookie = "__Host-session"
	flowCookie    = "__Host-oauth"
)

type Info struct {
	Version   string
	BuildDate string
}

type Server struct {
	App    *app.App
	Static fs.FS // Frontend-Build
	Info   Info

	oidc                                    oidcCache
	loginRate, inviteRate, uploadRate       *auth.Limiter
	joinRate, previewRate, invitationClicks *auth.Limiter
	backoff                                 *auth.Backoff
}

func New(a *app.App, static fs.FS, info Info) *Server {
	now := func() time.Time { return a.Now() }
	limit := func(max int, w time.Duration) *auth.Limiter { return &auth.Limiter{Max: max, Window: w, Now: now} }
	return &Server{
		App: a, Static: static, Info: info,
		loginRate:        limit(10, time.Minute),
		inviteRate:       limit(10, time.Hour),
		uploadRate:       limit(20, 10*time.Minute),
		previewRate:      limit(120, time.Minute),
		joinRate:         limit(60, time.Minute),
		invitationClicks: limit(20, time.Minute),
		backoff:          &auth.Backoff{Now: now},
	}
}

// SweepInterval ist der Abstand, in dem abgelaufene Rate-Limit-Einträge (IP-Adressen) verfallen.
const SweepInterval = 5 * time.Minute

// Sweep verwirft abgelaufene Rate-Limit-Einträge.
func (s *Server) Sweep() {
	for _, l := range []*auth.Limiter{s.loginRate, s.inviteRate, s.uploadRate, s.joinRate, s.previewRate, s.invitationClicks} {
		l.Sweep()
	}
	s.backoff.Sweep()
}

// RunSweeper läuft, bis ctx endet.
func (s *Server) RunSweeper(ctx context.Context) {
	tick := time.NewTicker(SweepInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.Sweep()
		}
	}
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// Handler trennt nach Hostname: Admin-Routen gibt es nur auf der Admin-Domain.
func (s *Server) Handler() http.Handler {
	public, admin := s.publicMux(), s.adminMux()
	adminHost := hostOf(s.App.Cfg.AdminBaseURL)
	return s.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz.txt" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			if err := s.App.Store.DB.PingContext(r.Context()); err != nil {
				http.Error(w, "fehler", http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, "ok\n")
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if strings.EqualFold(host, adminHost) {
			admin.ServeHTTP(w, r)
			return
		}
		public.ServeHTTP(w, r)
	}))
}

func (s *Server) common(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/meta", s.meta)
	mux.Handle("GET /assets/", s.assets())
	mux.HandleFunc("GET /datenschutz/{$}", s.page)
}

func (s *Server) publicMux() *http.ServeMux {
	mux := http.NewServeMux()
	s.common(mux)
	mux.HandleFunc("GET /{$}", redirect("/datenschutz/", http.StatusMovedPermanently))
	mux.HandleFunc("GET /join/{$}", s.join)
	mux.HandleFunc("GET /hinweis/{$}", s.page)
	return mux
}

func (s *Server) adminMux() *http.ServeMux {
	mux := http.NewServeMux()
	s.common(mux)
	mux.HandleFunc("GET /{$}", redirect("/dashboard/", http.StatusFound))
	for _, p := range []string{"login", "dashboard", "bib", "einladungen", "interessensabwaegung"} {
		mux.HandleFunc("GET /"+p+"/{$}", s.page)
	}

	mux.HandleFunc("POST /auth/login", s.sameOrigin(s.passwordLogin))
	mux.HandleFunc("GET /auth/google/login", s.googleLogin)
	mux.HandleFunc("GET /auth/google/callback", s.googleCallback)
	mux.HandleFunc("POST /auth/logout", s.sameOrigin(s.logout))
	mux.HandleFunc("GET /invite/{token}", s.invite)
	mux.HandleFunc("GET /api/me", s.require(s.me, auth.RoleAdmin, auth.RoleFirstAdmin))

	// Einladen dürfen beide Rollen, alles Weitere nur Admins
	mux.HandleFunc("GET /api/invitations", s.require(s.listInvitations, auth.RoleAdmin, auth.RoleFirstAdmin))
	mux.HandleFunc("POST /api/invitations", s.require(s.createInvitation, auth.RoleAdmin, auth.RoleFirstAdmin))

	admin := func(pattern string, h handler) { mux.HandleFunc(pattern, s.require(h, auth.RoleAdmin)) }
	admin("GET /api/invite-url", s.getInviteURL)
	admin("POST /api/invite-url", s.setInviteURL)
	admin("POST /api/invite-url/check", s.checkInviteURL)
	admin("GET /api/stats", s.stats)
	admin("POST /api/logo", s.uploadLogo)
	admin("GET /api/logo/{name}", s.showLogo)
	admin("POST /api/logo/{name}/rembg", s.removeBackground)
	admin("GET /api/qr", s.library)
	admin("POST /api/qr", s.saveQR)
	admin("GET /api/qr/layout", s.layout)
	admin("POST /api/qr/preview", s.previewQR)
	admin("GET /api/qr/files/{file}", s.qrFile)
	return mux
}

func redirect(to string, code int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, to, code) }
}

// ---- Middleware -----------------------------------------------------------

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// logPath entfernt Geheimnisse und frei wählbare Teile aus dem Pfad.
func logPath(r *http.Request) string {
	if r.Pattern != "" {
		_, p, _ := strings.Cut(r.Pattern, " ")
		return p
	}
	if strings.HasPrefix(r.URL.Path, "/invite/") {
		return "/invite/{token}"
	}
	return "(unbekannt)"
}

// middleware setzt Sicherheits-Header und schreibt ein Zugriffslog ohne IP, Query und User-Agent.
func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "+
			"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// Einladungs-Token stehen in der URL, deshalb nie als Referrer weitergeben
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		start := time.Now()
		defer func() {
			if v := recover(); v != nil {
				s.App.Log.Error("Panik im Handler", "path", logPath(r), "value", v)
				sw.WriteHeader(http.StatusInternalServerError)
			}
			if r.URL.Path != "/healthz.txt" {
				s.App.Log.Info("request", "method", r.Method, "path", logPath(r), "status", sw.status, "ms", time.Since(start).Milliseconds())
			}
		}()
		// Das Muster ermittelt erst der jeweilige Mux; er setzt r.Pattern auf derselben Anfrage
		next.ServeHTTP(sw, r)
	})
}

// clientKey dient nur den Rate-Limits im Arbeitsspeicher.
func (s *Server) clientKey(r *http.Request) string {
	if s.App.Cfg.TrustProxy {
		// Der letzte Eintrag stammt vom eigenen Reverse-Proxy
		if xff := r.Header.Values("X-Forwarded-For"); len(xff) > 0 {
			parts := strings.Split(xff[len(xff)-1], ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// sameOrigin ist der CSRF-Schutz: schreibende Anfragen brauchen den Origin der Admin-Domain.
func (s *Server) sameOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != s.App.Cfg.AdminBaseURL {
			fail(w, http.StatusForbidden, "Anfrage von fremder Herkunft abgelehnt")
			return
		}
		next(w, r)
	}
}

type handler func(http.ResponseWriter, *http.Request, auth.Session)

func (s *Server) session(w http.ResponseWriter, r *http.Request) (auth.Session, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return auth.Session{}, auth.ErrNoSession
	}
	sess, fresh, err := s.App.Sessions.Refresh(c.Value)
	if err != nil {
		return auth.Session{}, err
	}
	setCookie(w, sessionCookie, fresh, int(sess.Expires.Sub(s.App.Now()).Seconds()))
	return sess, nil
}

// require prüft Sitzung, Rolle und Herkunft serverseitig.
func (s *Server) require(next handler, roles ...string) http.HandlerFunc {
	return s.sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		sess, err := s.session(w, r)
		if errors.Is(err, auth.ErrNoSession) {
			fail(w, http.StatusUnauthorized, "Bitte anmelden")
			return
		}
		if err != nil {
			s.serverError(w, "Sitzungsprüfung", err)
			return
		}
		for _, role := range roles {
			if sess.Role == role {
				next(w, r, sess)
				return
			}
		}
		fail(w, http.StatusForbidden, "Keine Berechtigung")
	})
}

func setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	// SameSite=Lax: Strict würde das Cookie beim Rücksprung von Google nicht mitsenden
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

// ---- Antworten ------------------------------------------------------------

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}

func (s *Server) serverError(w http.ResponseWriter, what string, err error) {
	s.App.Log.Error(what+" fehlgeschlagen", "error", err)
	fail(w, http.StatusInternalServerError, "Interner Fehler")
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "Ungültige Anfrage")
		return false
	}
	return true
}

// ---- Öffentliche Seiten ---------------------------------------------------

func (s *Server) page(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(s.Static, "index.html")
	if err != nil {
		http.Error(w, "Frontend fehlt", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// assets liefert die gebauten Dateien; ihre Namen enthalten einen Inhalts-Hash.
func (s *Server) assets() http.Handler {
	files := http.FileServerFS(s.Static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info, err := fs.Stat(s.Static, strings.TrimPrefix(path.Clean(r.URL.Path), "/"))
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		files.ServeHTTP(w, r)
	})
}

func (s *Server) meta(w http.ResponseWriter, _ *http.Request) {
	reply(w, http.StatusOK, map[string]string{
		"version": s.Info.Version, "build_date": s.Info.BuildDate,
		"fallback_url": s.App.Cfg.FallbackInviteURL,
		"public_url":   s.App.Cfg.PublicBaseURL, "admin_url": s.App.Cfg.AdminBaseURL,
	})
}

// join prüft den Invite live und leitet mit 302 weiter (nie 301, nie gecacht).
func (s *Server) join(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	hint := s.App.Cfg.PublicBaseURL + "/hinweis/"
	if !s.joinRate.Allow(s.clientKey(r)) {
		http.Redirect(w, r, hint, http.StatusFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if target, ok := s.App.CheckInvite(ctx); ok {
		http.Redirect(w, r, target, http.StatusFound)
		return
	}
	http.Redirect(w, r, hint, http.StatusFound)
}
