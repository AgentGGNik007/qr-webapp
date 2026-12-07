// Package app verbindet die Bausteine zur Fachlogik: Invite-Prüfung, Bibliothek, Statistik, Zeitplan.
package app

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
	_ "time/tzdata" // Zeitzonen im statischen Binary

	"github.com/AgentGGNik007/qr-webapp/backend/internal/auth"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/config"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/discord"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/logo"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/mail"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/shlink"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/store"
)

const (
	KeyInviteURL = "discord_invite_url"
	KeyMailSent  = "error_mail_last_sent"

	mailCooldown = 24 * time.Hour
	mailRetry    = 5 * time.Minute // Pause nach einem fehlgeschlagenen Versand
)

// Berlin ist die Zeitzone für Zeitplan und Statistik.
var Berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return l
}()

type App struct {
	Cfg      config.Config
	Store    *store.Store
	Sessions *auth.Sessions
	Invites  *auth.Invites
	Discord  *discord.Checker
	Mail     mail.Sender
	Logo     *logo.Service
	Shlink   *shlink.Client
	Log      *slog.Logger
	Now      func() time.Time

	mailMu      sync.Mutex
	lastAttempt time.Time
}

func New(cfg config.Config, st *store.Store, log *slog.Logger) *App {
	a := &App{Cfg: cfg, Store: st, Log: log, Now: time.Now}
	now := func() time.Time { return a.Now() }
	a.Sessions = &auth.Sessions{DB: st.DB, Secret: cfg.JWTSecret, Now: now}
	a.Invites = &auth.Invites{DB: st.DB, Now: now}
	a.Discord = discord.New(cfg.DiscordAPIBase, cfg.DiscordGuildID)
	a.Mail = mail.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Password: cfg.SMTPPassword,
		From: cfg.SMTPFrom, FromName: cfg.SMTPFromName, CAFile: cfg.SMTPCAFile}
	a.Logo = logo.NewService(cfg.RembgURL)
	a.Shlink = shlink.New(cfg.ShlinkAPIURL, cfg.ShlinkAPIKey)
	return a
}

// CheckInvite prüft den gespeicherten Link live und verschickt bei Fehler eine Warnmail.
func (a *App) CheckInvite(ctx context.Context) (url string, ok bool) {
	url, err := a.Store.Setting(KeyInviteURL)
	if err != nil {
		a.Log.Error("Einstellung nicht lesbar", "error", err)
		return "", false
	}
	if url == "" {
		return "", false
	}
	if err := a.Discord.Check(ctx, url); err != nil {
		// Ein abgebrochener Aufruf des Besuchers ist kein Fehler des Links
		if ctx.Err() == nil {
			a.Log.Warn("Invite-Prüfung fehlgeschlagen", "error", err)
			go a.WarnMail(url, err.Error())
		}
		return url, false
	}
	return url, true
}

// WarnMail verschickt höchstens eine Warnmail je 24 Stunden.
func (a *App) WarnMail(url, reason string) {
	a.mailMu.Lock()
	defer a.mailMu.Unlock()
	now := a.Now()
	last, err := a.Store.Setting(KeyMailSent)
	if err != nil {
		a.Log.Error("Einstellung nicht lesbar", "error", err)
		return
	}
	if ts, err := strconv.ParseInt(last, 10, 64); err == nil && now.Sub(time.Unix(ts, 0)) < mailCooldown {
		return
	}
	if now.Sub(a.lastAttempt) < mailRetry {
		return
	}
	a.lastAttempt = now
	err = a.Mail.Send(mail.Message{
		To:      a.Cfg.NotifyEmail,
		Subject: "Warnung: Discord Invite Link nicht erreichbar oder ungültig",
		Text: "Die Überprüfung des Discord Invite Links hat einen Fehler ergeben.\n\n" +
			"URL: " + url + "\n" +
			"Grund: " + reason + "\n" +
			"Zeitpunkt: " + now.In(Berlin).Format("02.01.2006 15:04:05") + "\n\n" +
			"Bitte Link im Dashboard aktualisieren:\n" + a.Cfg.AdminBaseURL + "/dashboard/\n",
	})
	if err != nil {
		a.Log.Error("Warnmail nicht versendet", "recipient", mail.Redact(a.Cfg.NotifyEmail), "error", err)
		return
	}
	if err := a.Store.SetSetting(KeyMailSent, strconv.FormatInt(now.Unix(), 10)); err != nil {
		a.Log.Error("Zeitpunkt der Warnmail nicht gespeichert", "error", err)
	}
	a.Log.Info("Warnmail versendet", "recipient", mail.Redact(a.Cfg.NotifyEmail))
}

// UploadDir enthält die temporären Logos des Wizards.
func (a *App) UploadDir() string { return filepath.Join(a.Cfg.DataDir, "uploads") }

// EnsureDirs legt die Arbeitsverzeichnisse an.
func (a *App) EnsureDirs() error {
	for _, d := range []string{a.UploadDir(), a.Cfg.QRAssetsDir} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return err
		}
	}
	return nil
}
