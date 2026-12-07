package web

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/app"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/auth"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/config"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/mail"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/store"
)

const (
	publicURL = "https://qr.example.test"
	adminURL  = "https://admin.example.test"
	guild     = "1000"
	password  = "ein-langes-testpasswort"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type outbox struct {
	mu   sync.Mutex
	sent []mail.Message
	err  error
}

func (o *outbox) Send(m mail.Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.err != nil {
		return o.err
	}
	o.sent = append(o.sent, m)
	return nil
}
func (o *outbox) count() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.sent) }

// fakeOIDC ist ein Mock-Anbieter mit PKCE-Prüfung.
type fakeOIDC struct {
	*httptest.Server
	key      *rsa.PrivateKey
	clock    *clock
	email    string
	verified bool
	nonceOff bool

	mu    sync.Mutex
	codes map[string][2]string // code -> nonce, challenge
}

func newOIDC(t *testing.T, c *clock) *fakeOIDC {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeOIDC{key: key, clock: c, verified: true, codes: map[string][2]string{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, 200, map[string]any{"issuer": f.URL, "authorization_endpoint": f.URL + "/auth", "token_endpoint": f.URL + "/token",
			"jwks_uri": f.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		b := base64.RawURLEncoding.EncodeToString
		reply(w, 200, map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "k", "alg": "RS256", "use": "sig",
			"n": b(key.N.Bytes()), "e": b(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		v, ok := f.codes[r.FormValue("code")]
		delete(f.codes, r.FormValue("code"))
		f.mu.Unlock()
		sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
		if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != v[1] {
			reply(w, 400, map[string]string{"error": "invalid_grant"})
			return
		}
		now := f.clock.Now()
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": f.URL, "aud": "client", "sub": "1",
			"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "nonce": v[0], "email": f.email, "email_verified": f.verified})
		tok.Header["kid"] = "k"
		signed, _ := tok.SignedString(key)
		reply(w, 200, map[string]any{"access_token": "a", "token_type": "Bearer", "id_token": signed})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// authorize simuliert die Zustimmung bei Google und liefert die Callback-URL.
func (f *fakeOIDC) authorize(t *testing.T, location string) string {
	u, err := url.Parse(location)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for _, k := range []string{"state", "nonce", "code_challenge"} {
		if q.Get(k) == "" {
			t.Fatalf("Parameter %s fehlt", k)
		}
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != adminURL+"/auth/google/callback" {
		t.Fatalf("falsche Anfrage: %s", location)
	}
	code, _ := auth.RandomToken()
	nonce := q.Get("nonce")
	if f.nonceOff {
		nonce = "falsch"
	}
	f.mu.Lock()
	f.codes[code] = [2]string{nonce, q.Get("code_challenge")}
	f.mu.Unlock()
	return "/auth/google/callback?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
}

type env struct {
	t       *testing.T
	app     *app.App
	clock   *clock
	mail    *outbox
	oidc    *fakeOIDC
	handler http.Handler
	discord struct {
		sync.Mutex
		status int
		guild  string
	}
}

func newEnv(t *testing.T) *env {
	e := &env{t: t, clock: &clock{t: time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)}, mail: &outbox{}}
	e.oidc = newOIDC(t, e.clock)
	e.discord.status, e.discord.guild = 200, guild
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.discord.Lock()
		defer e.discord.Unlock()
		reply(w, e.discord.status, map[string]any{"guild": map[string]string{"id": e.discord.guild}})
	}))
	t.Cleanup(api.Close)
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	st, err := store.Open(dir + "/app.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Config{PublicBaseURL: publicURL, AdminBaseURL: adminURL, ShlinkBaseURL: "https://shlink.qr.framenode.net",
		ShlinkSlug: "j", ShlinkAPIURL: "http://127.0.0.1:1", ShlinkDBPath: dir + "/none", DiscordGuildID: guild, DiscordAPIBase: api.URL,
		FirstAdminUser: "boot", FirstAdminHash: hash, GoogleClientID: "client", GoogleClientSecret: "secret", OIDCIssuer: e.oidc.URL,
		JWTSecret: []byte(strings.Repeat("s", 40)), NotifyEmail: "team@example.test", DataDir: dir, QRAssetsDir: dir + "/qr",
		RembgURL: "http://127.0.0.1:1", UploadTTL: 24 * time.Hour, VisitRetentionMonth: 24, TrustProxy: true,
		FallbackInviteURL: "https://example.test/fallback"}
	e.app = app.New(cfg, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.app.Now, e.app.Mail = e.clock.Now, e.mail
	if err := e.app.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	static := fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}
	e.handler = New(e.app, static, Info{}).Handler()
	return e
}

type client struct {
	e       *env
	cookies map[string]string
	origin  string
}

func (e *env) client() *client {
	return &client{e: e, cookies: map[string]string{}, origin: adminURL}
}

func (c *client) do(method, target string, body any) *httptest.ResponseRecorder {
	c.e.t.Helper()
	if strings.HasPrefix(target, "/") {
		target = adminURL + target
	}
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, r)
	if method != http.MethodGet && c.origin != "" {
		req.Header.Set("Origin", c.origin)
	}
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	w := httptest.NewRecorder()
	c.e.handler.ServeHTTP(w, req)
	for _, k := range w.Result().Cookies() {
		if k.MaxAge < 0 {
			delete(c.cookies, k.Name)
			continue
		}
		if !k.Secure || !k.HttpOnly || k.SameSite != http.SameSiteLaxMode || k.Path != "/" {
			c.e.t.Fatalf("Cookie-Attribute falsch: %+v", k)
		}
		c.cookies[k.Name] = k.Value
	}
	return w
}

func (c *client) expect(code int, method, target string, body any) *httptest.ResponseRecorder {
	c.e.t.Helper()
	w := c.do(method, target, body)
	if w.Code != code {
		c.e.t.Fatalf("%s %s: HTTP %d statt %d: %s", method, target, w.Code, code, w.Body)
	}
	return w
}

func (e *env) firstAdmin() *client {
	c := e.client()
	c.expect(200, "POST", "/auth/login", map[string]string{"username": "boot", "password": password})
	return c
}

// invite verschickt eine Einladung und liefert den Pfad aus der Mail.
func (e *env) invite(email string) string {
	e.t.Helper()
	e.firstAdmin().expect(201, "POST", "/api/invitations", map[string]string{"email": email})
	m := e.mail.sent[len(e.mail.sent)-1]
	i := strings.Index(m.Text, adminURL+"/invite/")
	if i < 0 || m.HTML == "" {
		e.t.Fatal("Einladungsmail ohne Link oder HTML")
	}
	link, _, _ := strings.Cut(m.Text[i:], "\n")
	return strings.TrimPrefix(link, adminURL)
}

// google durchläuft Start-URL und Callback und liefert das Weiterleitungsziel.
func (c *client) google(start, email string) string {
	c.e.t.Helper()
	w := c.expect(302, "GET", start, nil)
	loc := w.Header().Get("Location")
	if !strings.HasPrefix(loc, c.e.oidc.URL) {
		return loc
	}
	c.e.oidc.email = email
	return c.expect(302, "GET", c.e.oidc.authorize(c.e.t, loc), nil).Header().Get("Location")
}

func (e *env) admin() *client {
	e.t.Helper()
	c := e.client()
	if got := c.google(e.invite("a@example.test"), "a@example.test"); got != adminURL+"/dashboard/" {
		e.t.Fatalf("Ziel %s", got)
	}
	return c
}

func TestInvitationFlow(t *testing.T) {
	e := newEnv(t)
	path := e.invite("Person@Example.test")

	// Token liegt nur als Hash in der Datenbank
	var hash string
	if err := e.app.Store.DB.QueryRow(`SELECT token_hash FROM invitations`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if token := strings.TrimPrefix(path, "/invite/"); hash == token || hash != auth.HashToken(token) {
		t.Fatal("Token nicht gehasht gespeichert")
	}

	// Falsche Adresse: abgelehnt, Einladung bleibt einlösbar
	wrong := e.client()
	if got := wrong.google(path, "other@example.test"); got != "/login/?fehler=abgelehnt" {
		t.Fatalf("Mail-Mismatch: %s", got)
	}
	if wrong.cookies[sessionCookie] != "" {
		t.Fatal("Sitzung trotz falscher Adresse")
	}
	// Unbestätigte Adresse
	e.oidc.verified = false
	if got := e.client().google(path, "person@example.test"); got != "/login/?fehler=anmeldung" {
		t.Fatalf("email_verified=false: %s", got)
	}
	e.oidc.verified = true
	// Falsche Nonce
	e.oidc.nonceOff = true
	if got := e.client().google(path, "person@example.test"); got != "/login/?fehler=anmeldung" {
		t.Fatalf("Nonce: %s", got)
	}
	e.oidc.nonceOff = false

	ok := e.client()
	if got := ok.google(path, "PERSON@example.test"); got != adminURL+"/dashboard/" {
		t.Fatalf("Einladung: %s", got)
	}
	ok.expect(200, "GET", "/api/stats", nil)

	// Einmalig
	if got := e.client().google(path, "person@example.test"); got != "/login/?fehler=einladung" {
		t.Fatalf("zweite Einlösung: %s", got)
	}
	// Folgeanmeldung nur für bekannte Admins
	if got := e.client().google("/auth/google/login", "person@example.test"); got != adminURL+"/dashboard/" {
		t.Fatalf("Folgeanmeldung: %s", got)
	}
	if got := e.client().google("/auth/google/login", "other@example.test"); got != "/login/?fehler=abgelehnt" {
		t.Fatalf("Fremde Adresse: %s", got)
	}
}

func TestInvitationExpiresAfterThreeHours(t *testing.T) {
	e := newEnv(t)
	path := e.invite("a@example.test")
	e.clock.Add(auth.InviteTTL - time.Second)
	e.client().expect(302, "GET", path, nil)
	if loc := e.client().expect(302, "GET", path, nil).Header().Get("Location"); !strings.HasPrefix(loc, e.oidc.URL) {
		t.Fatalf("kurz vor Ablauf abgelehnt: %s", loc)
	}
	e.clock.Add(2 * time.Second)
	if got := e.client().google(path, "a@example.test"); got != "/login/?fehler=einladung" {
		t.Fatalf("abgelaufen: %s", got)
	}
}

func TestStateMustMatch(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	loc := c.expect(302, "GET", e.invite("a@example.test"), nil).Header().Get("Location")
	e.oidc.email = "a@example.test"
	cb := e.oidc.authorize(t, loc)
	got := c.expect(302, "GET", strings.Replace(cb, "state=", "state=x", 1), nil).Header().Get("Location")
	if got != "/login/?fehler=anmeldung" {
		t.Fatalf("state: %s", got)
	}
	// Ohne Flow-Cookie (fremder Browser)
	if got := e.client().expect(302, "GET", cb, nil).Header().Get("Location"); got != "/login/?fehler=anmeldung" {
		t.Fatalf("ohne Cookie: %s", got)
	}
}

func TestSessionSlidingAndMaximum(t *testing.T) {
	e := newEnv(t)
	c := e.admin()

	// Aktivität alle 23 h verlängert die Sitzung
	for i := 0; i < 7; i++ {
		e.clock.Add(23 * time.Hour)
		c.expect(200, "GET", "/api/me", nil)
	}
	// 161 h seit Anmeldung; nach 168 h ist trotz Aktivität Schluss
	e.clock.Add(6 * time.Hour)
	c.expect(200, "GET", "/api/me", nil)
	e.clock.Add(time.Hour + time.Second)
	c.expect(401, "GET", "/api/me", nil)

	// Ohne Aktivität nach 24 h abgelaufen
	idle := e.client()
	idle.google("/auth/google/login", "a@example.test")
	e.clock.Add(24*time.Hour + time.Second)
	idle.expect(401, "GET", "/api/me", nil)
}

func TestSessionRejectsForgeryAndLogout(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	good := c.cookies[sessionCookie]

	parts := strings.Split(good, ".")
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + parts[1] + "."
	other, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"aud": "session", "role": "admin", "jti": "x",
		"exp": e.clock.Now().Add(time.Hour).Unix()}).SignedString([]byte(strings.Repeat("x", 40)))
	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{"aud": "session", "role": "admin",
		"exp": e.clock.Now().Add(time.Hour).Unix()}).SignedString(e.app.Cfg.JWTSecret)
	for name, token := range map[string]string{"alg none": none, "fremdes Secret": other, "anderer Algorithmus": hs512} {
		forged := e.client()
		forged.cookies[sessionCookie] = token
		if w := forged.do("GET", "/api/me", nil); w.Code != 401 {
			t.Fatalf("%s akzeptiert: %d", name, w.Code)
		}
	}

	c.expect(200, "POST", "/auth/logout", nil)
	replay := e.client()
	replay.cookies[sessionCookie] = good
	replay.expect(401, "GET", "/api/me", nil)
}

var adminOnly = [][2]string{
	{"GET", "/api/invite-url"}, {"POST", "/api/invite-url"}, {"POST", "/api/invite-url/check"}, {"GET", "/api/stats"},
	{"POST", "/api/logo"}, {"GET", "/api/logo/x"}, {"POST", "/api/logo/x/rembg"}, {"GET", "/api/qr"}, {"POST", "/api/qr"},
	{"GET", "/api/qr/layout"}, {"POST", "/api/qr/preview"}, {"GET", "/api/qr/files/20260101_000000.png"},
}

func TestRoles(t *testing.T) {
	e := newEnv(t)
	anon, boot := e.client(), e.firstAdmin()
	for _, r := range adminOnly {
		anon.expect(401, r[0], r[1], nil)
		boot.expect(403, r[0], r[1], nil)
	}
	anon.expect(401, "GET", "/api/invitations", nil)
	anon.expect(401, "POST", "/api/invitations", map[string]string{"email": "a@example.test"})
	boot.expect(200, "GET", "/api/invitations", nil)

	admin := e.admin()
	admin.expect(200, "GET", "/api/qr", nil)
	admin.expect(201, "POST", "/api/invitations", map[string]string{"email": "b@example.test"})

	// Admin-API existiert auf der öffentlichen Domain nicht
	for _, r := range adminOnly {
		admin.expect(404, r[0], publicURL+r[1], nil)
	}
	admin.expect(404, "GET", publicURL+"/dashboard/", nil)
	admin.expect(404, "GET", publicURL+"/invite/abc", nil)
}

func TestCSRF(t *testing.T) {
	e := newEnv(t)
	c := e.admin()
	for _, origin := range []string{"", "https://evil.test", publicURL, "null"} {
		c.origin = origin
		c.expect(403, "POST", "/api/invitations", map[string]string{"email": "b@example.test"})
		c.expect(403, "POST", "/auth/logout", nil)
		c.expect(403, "POST", "/auth/login", map[string]string{"username": "boot", "password": password})
	}
}

func TestFirstAdminBackoff(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	for i := 0; i < 5; i++ {
		c.expect(401, "POST", "/auth/login", map[string]string{"username": "boot", "password": "falsch"})
	}
	c.expect(429, "POST", "/auth/login", map[string]string{"username": "boot", "password": password})
	e.clock.Add(time.Minute)
	c.expect(200, "POST", "/auth/login", map[string]string{"username": "boot", "password": password})
}

func TestInvitationMailFailureStaysVisible(t *testing.T) {
	e := newEnv(t)
	e.mail.err = errors.New("kaputt")
	c := e.firstAdmin()
	c.expect(502, "POST", "/api/invitations", map[string]string{"email": "a@example.test"})
	body := c.expect(200, "GET", "/api/invitations", nil).Body.String()
	if !strings.Contains(body, `"sent":false`) {
		t.Fatal(body)
	}
	c.expect(400, "POST", "/api/invitations", map[string]string{"email": "a@example.test\r\nBcc: x@y.test"})
}

func (e *env) waitMails(n int) {
	e.t.Helper()
	for i := 0; i < 200 && e.mail.count() < n; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(30 * time.Millisecond)
	if got := e.mail.count(); got != n {
		e.t.Fatalf("%d Mails statt %d", got, n)
	}
}

func TestJoinAndMailCooldown(t *testing.T) {
	e := newEnv(t)
	join := func(want string) {
		t.Helper()
		w := e.client().expect(302, "GET", publicURL+"/join/", nil)
		if w.Header().Get("Location") != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("Ziel %q, Header %v", w.Header().Get("Location"), w.Header())
		}
	}
	hint := publicURL + "/hinweis/"
	join(hint) // noch keine URL gesetzt
	e.waitMails(0)

	if err := e.app.Store.SetSetting(app.KeyInviteURL, "https://discord.gg/abc123"); err != nil {
		t.Fatal(err)
	}
	join("https://discord.gg/abc123")

	e.discord.Lock()
	e.discord.guild = "999" // Invite gehört zu fremdem Server
	e.discord.Unlock()
	join(hint)
	e.waitMails(1)
	join(hint)
	e.clock.Add(23 * time.Hour)
	// auch eine geänderte URL hebt den Cooldown nicht auf
	if err := e.app.Store.SetSetting(app.KeyInviteURL, "https://discord.gg/neu"); err != nil {
		t.Fatal(err)
	}
	join(hint)
	e.waitMails(1)
	e.clock.Add(time.Hour)
	e.discord.Lock()
	e.discord.status = 404 // abgelaufen
	e.discord.Unlock()
	join(hint)
	e.waitMails(2)
}

func TestFailedWarnMailIsRetried(t *testing.T) {
	e := newEnv(t)
	e.mail.err = errors.New("kaputt")
	e.app.WarnMail("https://discord.gg/a", "x")
	e.mail.err = nil
	e.app.WarnMail("https://discord.gg/a", "x") // zu früh
	e.waitMails(0)
	e.clock.Add(6 * time.Minute)
	e.app.WarnMail("https://discord.gg/a", "x")
	e.waitMails(1)
}

func TestJoinRateLimit(t *testing.T) {
	e := newEnv(t)
	if err := e.app.Store.SetSetting(app.KeyInviteURL, "https://discord.gg/abc"); err != nil {
		t.Fatal(err)
	}
	c := e.client()
	for i := 0; i < 61; i++ {
		got := c.expect(302, "GET", publicURL+"/join/", nil).Header().Get("Location")
		if want := i < 60; strings.HasPrefix(got, "https://discord.gg/") != want {
			t.Fatalf("Aufruf %s: %s", strconv.Itoa(i+1), got)
		}
	}
}

func TestSecurityHeadersAndRoutes(t *testing.T) {
	e := newEnv(t)
	c := e.client()
	w := c.expect(200, "GET", publicURL+"/datenschutz/", nil)
	for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy"} {
		if w.Header().Get(h) == "" {
			t.Fatalf("%s fehlt", h)
		}
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatal("frame-ancestors fehlt")
	}
	c.expect(200, "GET", publicURL+"/hinweis/", nil)
	c.expect(200, "GET", "http://127.0.0.1:8080/healthz.txt", nil)
	c.expect(301, "GET", publicURL+"/", nil)
	c.expect(404, "GET", publicURL+"/assets/", nil)
	c.expect(404, "GET", publicURL+"/zero-trust/dashboard/", nil)
}
