package app

import (
	"context"
	"time"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/shlink"
)

type slot struct{ hour, minute int }

// Zeitplan in Europe/Berlin: Invite-Prüfung um 23:00 und 00:01.
var schedule = []slot{{23, 0}, {0, 1}}

// NextRun liefert den nächsten geplanten Zeitpunkt nach t.
func NextRun(t time.Time) time.Time {
	t = t.In(Berlin)
	var next time.Time
	for add := 0; add <= 1; add++ {
		y, m, d := t.AddDate(0, 0, add).Date()
		for _, s := range schedule {
			c := time.Date(y, m, d, s.hour, s.minute, 0, 0, Berlin)
			if c.After(t) && (next.IsZero() || c.Before(next)) {
				next = c
			}
		}
	}
	return next
}

// RunScheduled führt den Lauf für den Zeitpunkt aus. Doppelte Läufe (Neustart) verhindert job_runs.
func (a *App) RunScheduled(ctx context.Context, at time.Time) {
	at = at.In(Berlin)
	ok, err := a.Store.ClaimJob("scheduled", at.Format("2006-01-02T15:04"), a.Now())
	if err != nil {
		a.Log.Error("Zeitplan: Lauf nicht reservierbar", "error", err)
		return
	}
	if !ok {
		return
	}
	if _, valid := a.CheckInvite(ctx); valid {
		a.Log.Info("Zeitplan: Invite-Link gültig")
	}
	if at.Hour() == 0 {
		a.Daily(ctx)
	}
}

// InviteRetentionDays steht so auch in der Datenschutzerklärung.
const InviteRetentionDays = 30

// Daily trägt den Tag ein und löscht Daten nach Ablauf der Aufbewahrungsfrist. Mehrfach ausführbar.
func (a *App) Daily(ctx context.Context) {
	now := a.Now().In(Berlin)
	if _, err := a.Store.DB.Exec(`INSERT OR IGNORE INTO tracking_days (date, created_at) VALUES (?, ?)`,
		now.Format(iso), now.Format("2006-01-02 15:04:05")); err != nil {
		a.Log.Error("Tag nicht eingetragen", "error", err)
	}
	cutoff := now.AddDate(0, -a.Cfg.VisitRetentionMonth, 0)
	for query, arg := range map[string]any{
		`DELETE FROM tracking_days WHERE date < ?`: cutoff.Format(iso),
		`DELETE FROM job_runs WHERE ran_at < ?`:    now.AddDate(0, -1, 0).Unix(),
		// Einladungen enthalten Mailadressen: 30 Tage nach Annahme bzw. Ablauf löschen
		`DELETE FROM invitations WHERE COALESCE(used_at, expires_at) < ?`: now.AddDate(0, 0, -InviteRetentionDays).Unix(),
	} {
		if _, err := a.Store.DB.Exec(query, arg); err != nil {
			a.Log.Error("Aufräumen fehlgeschlagen", "error", err)
		}
	}
	if n, err := shlink.PruneVisits(ctx, a.Cfg.ShlinkDBPath, cutoff); err != nil {
		a.Log.Error("Alte Shlink-Besuche nicht gelöscht", "error", err)
	} else if n > 0 {
		a.Log.Info("Alte Shlink-Besuche gelöscht", "count", n)
	}
}

func (a *App) housekeeping() {
	if n, err := a.CleanupUploads(); err != nil {
		a.Log.Warn("Temp-Uploads nicht aufgeräumt", "error", err)
	} else if n > 0 {
		a.Log.Info("Temp-Uploads entfernt", "count", n)
	}
	if err := a.Sessions.Cleanup(); err != nil {
		a.Log.Warn("Sitzungen nicht aufgeräumt", "error", err)
	}
}

// Scheduler läuft, bis ctx endet. Verpasste Invite-Prüfungen werden nicht nachgeholt.
func (a *App) Scheduler(ctx context.Context) {
	a.Daily(ctx)
	a.housekeeping()
	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()
	next := NextRun(a.Now())
	// Minütlicher Takt: robust gegen Uhrsprünge und Ruhezustand des Hosts
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-hourly.C:
			a.housekeeping()
		case <-tick.C:
			if now := a.Now(); !now.Before(next) {
				a.RunScheduled(ctx, next)
				next = NextRun(now)
			}
		}
	}
}
