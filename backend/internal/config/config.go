// Package config liest die gesamte Konfiguration aus Umgebungsvariablen.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Listen string

	PublicBaseURL string
	AdminBaseURL  string
	ShlinkBaseURL string
	ShlinkSlug    string
	ShlinkAPIURL  string
	ShlinkAPIKey  string
	ShlinkDBPath  string

	DiscordGuildID    string
	DiscordAPIBase    string
	FallbackInviteURL string

	FirstAdminUser string
	FirstAdminHash string

	GoogleClientID     string
	GoogleClientSecret string
	OIDCIssuer         string
	JWTSecret          []byte

	SMTPHost     string
	SMTPPort     int
	SMTPUser     string
	SMTPPassword string
	SMTPFrom     string
	SMTPFromName string
	SMTPCAFile   string
	NotifyEmail  string

	DataDir     string
	QRAssetsDir string
	RembgURL    string

	UploadTTL           time.Duration
	VisitRetentionMonth int
	TrustProxy          bool
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

// Load liest die Umgebung. Es wird nicht geprüft, ob alle Pflichtwerte gesetzt sind (siehe Validate).
func Load() (Config, error) {
	c := Config{
		Listen:             env("LISTEN", ":8080"),
		PublicBaseURL:      strings.TrimRight(env("PUBLIC_BASE_URL", "https://qr.framenode.net"), "/"),
		AdminBaseURL:       strings.TrimRight(env("ADMIN_BASE_URL", "https://admin.framenode.net"), "/"),
		ShlinkBaseURL:      strings.TrimRight(env("SHLINK_BASE_URL", "https://shlink.qr.framenode.net"), "/"),
		ShlinkSlug:         env("SHLINK_SLUG", "j"),
		ShlinkAPIURL:       strings.TrimRight(env("SHLINK_API_URL", "http://shlink:8080"), "/"),
		ShlinkAPIKey:       env("SHLINK_API_KEY", ""),
		ShlinkDBPath:       env("SHLINK_DB_PATH", "/shlink/database.sqlite"),
		DiscordGuildID:     env("DISCORD_GUILD_ID", ""),
		DiscordAPIBase:     strings.TrimRight(env("DISCORD_API_BASE", "https://discord.com/api/v10"), "/"),
		FallbackInviteURL:  env("FALLBACK_INVITE_URL", "https://disboard.org/de/server/join/1364171332778070018"),
		FirstAdminUser:     env("FIRST_ADMIN_USER", ""),
		FirstAdminHash:     env("FIRST_ADMIN_PASSWORD_HASH", ""),
		GoogleClientID:     env("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret: env("GOOGLE_CLIENT_SECRET", ""),
		OIDCIssuer:         env("OIDC_ISSUER", "https://accounts.google.com"),
		JWTSecret:          []byte(env("JWT_SECRET", "")),
		SMTPHost:           env("SMTP_HOST", ""),
		SMTPUser:           env("SMTP_USER", ""),
		SMTPPassword:       env("SMTP_PASSWORD", ""),
		SMTPFrom:           env("SMTP_FROM", ""),
		SMTPFromName:       env("SMTP_FROM_NAME", "Framenode QR"),
		SMTPCAFile:         env("SMTP_CA_FILE", ""),
		NotifyEmail:        env("NOTIFY_EMAIL", ""),
		DataDir:            env("DATA_DIR", "/data"),
		QRAssetsDir:        env("QR_ASSETS_DIR", "/qr-assets"),
		RembgURL:           strings.TrimRight(env("REMBG_URL", "http://rembg:8000"), "/"),
		TrustProxy:         env("TRUST_PROXY", "true") == "true",
	}
	var err error
	if c.SMTPPort, err = strconv.Atoi(env("SMTP_PORT", "587")); err != nil {
		return c, fmt.Errorf("SMTP_PORT: %w", err)
	}
	if c.UploadTTL, err = time.ParseDuration(env("UPLOAD_TTL", "24h")); err != nil || c.UploadTTL <= 0 {
		return c, errors.New("UPLOAD_TTL: ungültige Dauer (Beispiel: 24h)")
	}
	if c.VisitRetentionMonth, err = strconv.Atoi(env("VISIT_RETENTION_MONTHS", "24")); err != nil || c.VisitRetentionMonth < 1 {
		return c, errors.New("VISIT_RETENTION_MONTHS: Zahl ab 1 erwartet")
	}
	return c, nil
}

// Validate bricht den Start ab, wenn sicherheitsrelevante Werte fehlen oder Platzhalter sind.
func (c Config) Validate() error {
	var bad []string
	need := func(name, v string) {
		if v == "" || strings.Contains(v, "CHANGE_ME") {
			bad = append(bad, name)
		}
	}
	need("JWT_SECRET", string(c.JWTSecret))
	need("SHLINK_API_KEY", c.ShlinkAPIKey)
	need("DISCORD_GUILD_ID", c.DiscordGuildID)
	need("FIRST_ADMIN_USER", c.FirstAdminUser)
	need("FIRST_ADMIN_PASSWORD_HASH", c.FirstAdminHash)
	need("GOOGLE_CLIENT_ID", c.GoogleClientID)
	need("GOOGLE_CLIENT_SECRET", c.GoogleClientSecret)
	need("SMTP_HOST", c.SMTPHost)
	need("SMTP_USER", c.SMTPUser)
	need("SMTP_PASSWORD", c.SMTPPassword)
	need("SMTP_FROM", c.SMTPFrom)
	need("NOTIFY_EMAIL", c.NotifyEmail)
	if len(bad) > 0 {
		return fmt.Errorf("fehlende oder noch nicht ersetzte Variablen: %s", strings.Join(bad, ", "))
	}
	if len(c.JWTSecret) < 32 {
		return errors.New("JWT_SECRET muss mindestens 32 Zeichen lang sein")
	}
	if !strings.HasPrefix(c.FirstAdminHash, "$argon2id$") {
		return errors.New("FIRST_ADMIN_PASSWORD_HASH ist kein argon2id-Hash (in der .env in einfache Anführungszeichen setzen)")
	}
	for name, v := range map[string]string{"PUBLIC_BASE_URL": c.PublicBaseURL, "ADMIN_BASE_URL": c.AdminBaseURL, "SHLINK_BASE_URL": c.ShlinkBaseURL} {
		u, err := url.Parse(v)
		if err != nil || u.Host == "" || u.Path != "" {
			return fmt.Errorf("%s muss die Form https://host haben", name)
		}
	}
	return nil
}

// QRContent ist der Inhalt aller QR-Codes. Gedruckte Codes hängen daran.
func (c Config) QRContent() string { return c.ShlinkBaseURL + "/" + c.ShlinkSlug }

// JoinURL ist das Ziel des Kurzlinks.
func (c Config) JoinURL() string { return c.PublicBaseURL + "/join/" }
