// Package legacy übernimmt Daten der alten PHP-App. Die alte Datei wird nur gelesen.
package legacy

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/app"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/discord"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/shlink"
)

type Count struct{ Read, Written, Skipped, Errors int }

// Report enthält nur Zahlen und technische Hinweise, keine personenbezogenen Daten.
type Report struct {
	Settings, Days, QRCodes, Slugs Count
	Notes                          []string
}

func (r Report) String() string {
	var b strings.Builder
	b.WriteString("Abgleichsbericht Migration\n")
	fmt.Fprintf(&b, "%-14s %8s %12s %12s %8s\n", "Bereich", "gelesen", "geschrieben", "übersprungen", "Fehler")
	for _, row := range []struct {
		name string
		c    Count
	}{{"Einstellungen", r.Settings}, {"Tage", r.Days}, {"QR-Codes", r.QRCodes}, {"Kurzlinks", r.Slugs}} {
		fmt.Fprintf(&b, "%-14s %8d %12d %12d %8d\n", row.name, row.c.Read, row.c.Written, row.c.Skipped, row.c.Errors)
	}
	for _, n := range r.Notes {
		b.WriteString("Hinweis: " + n + "\n")
	}
	return b.String()
}

// Failed meldet, ob mindestens ein Fehler auftrat.
func (r Report) Failed() bool {
	return r.Settings.Errors+r.Days.Errors+r.QRCodes.Errors+r.Slugs.Errors > 0
}

type Options struct {
	OldDB    string // Pfad zur alten app.sqlite (leer: überspringen)
	OldQRDir string // alte public/assets/qr (leer: überspringen)
	Shlink   *shlink.Client
	Slugs    []string // anzulegende Kurzcodes
	Target   string   // Ziel der Kurzlinks
	QRText   string   // Inhalt, den die alten Codes tragen
}

var (
	dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	qrRe   = regexp.MustCompile(`^qr_(\d{8}_\d{6})\.png$`)
)

// Run ist beliebig oft ausführbar: Vorhandenes wird übersprungen.
func Run(ctx context.Context, a *app.App, o Options) (Report, error) {
	var r Report
	if o.OldDB != "" {
		if err := database(a, o.OldDB, &r); err != nil {
			return r, err
		}
	}
	if o.OldQRDir != "" {
		if err := files(a, o, &r); err != nil {
			return r, err
		}
	}
	if o.Shlink != nil {
		slugs(ctx, o, &r)
	}
	return r, nil
}

func database(a *app.App, path string, r *Report) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("alte Datenbank: %w", err)
	}
	// immutable: auch keine -wal/-shm-Dateien neben dem Original anlegen
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?mode=ro&immutable=1"
	if info, err := os.Stat(path + "-wal"); err == nil && info.Size() > 0 {
		return errors.New("neben der alten Datenbank liegt eine nicht leere -wal-Datei; bitte zuerst mit sqlite3 \".backup\" eine Kopie erzeugen")
	}
	old, err := sql.Open("sqlite", dsn)
	if err != nil {
		return err
	}
	defer old.Close()

	rows, err := old.Query(`SELECT key, value FROM config`)
	if err != nil {
		return fmt.Errorf("alte Tabelle config: %w", err)
	}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			r.Settings.Errors++
			continue
		}
		r.Settings.Read++
		if key == app.KeyInviteURL {
			value = discord.Normalize(value)
			if _, ok := discord.ParseInvite(value); !ok {
				r.Settings.Errors++
				r.Notes = append(r.Notes, "gespeicherte Invite-URL hat kein gültiges Format")
				continue
			}
		} else if key != app.KeyMailSent {
			r.Settings.Skipped++ // Footer-Cache und URL-gebundener Cooldown entfallen
			continue
		}
		current, err := a.Store.Setting(key)
		if err == nil && current != "" {
			r.Settings.Skipped++
			if current != value {
				r.Notes = append(r.Notes, "Einstellung "+key+" weicht ab, neuer Wert bleibt")
			}
			continue
		}
		if err == nil {
			err = a.Store.SetSetting(key, value)
		}
		if err != nil {
			r.Settings.Errors++
		} else {
			r.Settings.Written++
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}

	// created_at gibt es erst seit 21.03.2026
	var hasCreated int
	if err := old.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('tracking_days') WHERE name = 'created_at'`).Scan(&hasCreated); err != nil {
		return err
	}
	query := `SELECT date, NULL FROM tracking_days`
	if hasCreated == 1 {
		query = `SELECT date, created_at FROM tracking_days`
	}
	rows, err = old.Query(query)
	if err != nil {
		return fmt.Errorf("alte Tabelle tracking_days: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var date string
		var created sql.NullString
		if err := rows.Scan(&date, &created); err != nil {
			r.Days.Errors++
			continue
		}
		r.Days.Read++
		if !dateRe.MatchString(date) {
			r.Days.Errors++
			continue
		}
		res, err := a.Store.DB.Exec(`INSERT OR IGNORE INTO tracking_days (date, created_at) VALUES (?, ?)`, date, created)
		if err != nil {
			r.Days.Errors++
		} else if n, _ := res.RowsAffected(); n == 1 {
			r.Days.Written++
		} else {
			r.Days.Skipped++
		}
	}
	return rows.Err()
}

func files(a *app.App, o Options, r *Report) error {
	entries, err := os.ReadDir(o.OldQRDir)
	if err != nil {
		return fmt.Errorf("alte QR-Dateien: %w", err)
	}
	for _, e := range entries {
		m := qrRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		stamp := m[1]
		r.QRCodes.Read++
		created, err := time.ParseInLocation("20060102_150405", stamp, app.Berlin)
		if err != nil {
			r.QRCodes.Errors++
			continue
		}
		var n int
		if err := a.Store.DB.QueryRow(`SELECT COUNT(*) FROM qr_codes WHERE stamp = ?`, stamp).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			r.QRCodes.Skipped++
			continue
		}
		failed := false
		for _, ext := range []string{"png", "svg"} {
			name := "qr_" + stamp + "." + ext
			if err := copyFile(filepath.Join(o.OldQRDir, name), filepath.Join(a.Cfg.QRAssetsDir, name)); err != nil {
				failed = true
				r.Notes = append(r.Notes, name+" konnte nicht übernommen werden")
			}
		}
		if failed {
			r.QRCodes.Errors++
			continue
		}
		if _, err := a.Store.DB.Exec(`INSERT INTO qr_codes (stamp, content, created_at) VALUES (?, ?, ?)`,
			stamp, o.QRText, created.Unix()); err != nil {
			return err
		}
		r.QRCodes.Written++
	}
	return nil
}

// copyFile überschreibt nie eine vorhandene Zieldatei.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if _, err := os.Stat(dst); err == nil {
		return nil
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func slugs(ctx context.Context, o Options, r *Report) {
	for _, slug := range o.Slugs {
		r.Slugs.Read++
		existing, err := o.Shlink.Get(ctx, slug)
		switch {
		case err == nil:
			r.Slugs.Skipped++
			if existing.LongURL != o.Target {
				r.Notes = append(r.Notes, fmt.Sprintf("Abweichung: Slug %q zeigt auf %s statt %s (nicht geändert)", slug, existing.LongURL, o.Target))
			}
		case errors.Is(err, shlink.ErrNotFound):
			if err := o.Shlink.Create(ctx, slug, o.Target); err != nil {
				r.Slugs.Errors++
				r.Notes = append(r.Notes, fmt.Sprintf("Slug %q nicht angelegt: %v", slug, err))
			} else {
				r.Slugs.Written++
			}
		default:
			r.Slugs.Errors++
			r.Notes = append(r.Notes, fmt.Sprintf("Slug %q nicht prüfbar: %v", slug, err))
		}
	}
}
