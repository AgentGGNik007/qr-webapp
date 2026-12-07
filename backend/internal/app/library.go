package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/auth"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/qr"
)

// LibrarySize: ältere QR-Codes werden wie bisher entfernt.
const LibrarySize = 10

var (
	stampRe  = regexp.MustCompile(`^\d{8}_\d{6}(_\d+)?$`)
	uploadRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

type QRItem struct {
	Stamp string `json:"stamp"`
	Label string `json:"label"`
	PNG   string `json:"png"`
	SVG   string `json:"svg"`
}

// ---- Temporäre Uploads ----------------------------------------------------

func (a *App) uploadPath(name string) string { return filepath.Join(a.UploadDir(), name+".png") }

// SaveUpload speichert ein geprüftes PNG unter einem zufälligen Namen.
func (a *App) SaveUpload(data []byte) (string, error) {
	name, err := auth.RandomToken()
	if err != nil {
		return "", err
	}
	if _, err := a.Store.DB.Exec(`INSERT INTO uploads (name, created_at) VALUES (?, ?)`, name, a.Now().Unix()); err != nil {
		return "", err
	}
	return name, os.WriteFile(a.uploadPath(name), data, 0o640)
}

// ReadUpload liefert fs.ErrNotExist für unbekannte oder ungültige Namen.
func (a *App) ReadUpload(name string) ([]byte, error) {
	if !uploadRe.MatchString(name) {
		return nil, fs.ErrNotExist
	}
	return os.ReadFile(a.uploadPath(name))
}

func (a *App) DropUpload(name string) {
	if !uploadRe.MatchString(name) {
		return
	}
	if err := os.Remove(a.uploadPath(name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		a.Log.Warn("Temporäre Datei nicht entfernt", "error", err)
		return
	}
	if _, err := a.Store.DB.Exec(`DELETE FROM uploads WHERE name = ?`, name); err != nil {
		a.Log.Warn("Upload-Eintrag nicht entfernt", "error", err)
	}
}

// CleanupUploads entfernt Reste abgebrochener Wizard-Läufe (App-eigene Temp-Dateien).
func (a *App) CleanupUploads() (int, error) {
	cutoff := a.Now().Add(-a.Cfg.UploadTTL)
	rows, err := a.Store.DB.Query(`SELECT name FROM uploads WHERE created_at < ?`, cutoff.Unix())
	if err != nil {
		return 0, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return 0, err
		}
		names = append(names, n)
	}
	rows.Close()
	for _, n := range names {
		a.DropUpload(n)
	}
	// Dateien ohne Datenbankeintrag (z. B. nach einem Absturz)
	entries, err := os.ReadDir(a.UploadDir())
	if err != nil {
		return len(names), err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && info.Mode().IsRegular() && info.ModTime().Before(cutoff) {
			if os.Remove(filepath.Join(a.UploadDir(), e.Name())) == nil {
				names = append(names, e.Name())
			}
		}
	}
	return len(names), nil
}

// ---- Bibliothek -----------------------------------------------------------

func (a *App) qrFile(stamp, ext string) string {
	return filepath.Join(a.Cfg.QRAssetsDir, "qr_"+stamp+"."+ext)
}

// QRFile liefert den Pfad zu einer Bibliotheksdatei, wenn der Eintrag existiert.
func (a *App) QRFile(stamp, ext string) (string, bool) {
	if !stampRe.MatchString(stamp) || (ext != "png" && ext != "svg") {
		return "", false
	}
	var n int
	if err := a.Store.DB.QueryRow(`SELECT COUNT(*) FROM qr_codes WHERE stamp = ?`, stamp).Scan(&n); err != nil || n == 0 {
		return "", false
	}
	return a.qrFile(stamp, ext), true
}

// SaveQR erzeugt PNG und SVG und trägt sie in die Bibliothek ein.
func (a *App) SaveQR(o qr.Options) (QRItem, error) {
	pngData, svgData, err := qr.Render(o)
	if err != nil {
		return QRItem{}, err
	}
	now := a.Now()
	base := now.In(Berlin).Format("20060102_150405")
	stamp := base
	for i := 2; ; i++ {
		res, err := a.Store.DB.Exec(`INSERT OR IGNORE INTO qr_codes (stamp, content, created_at) VALUES (?, ?, ?)`,
			stamp, o.Content, now.Unix())
		if err != nil {
			return QRItem{}, err
		}
		if n, _ := res.RowsAffected(); n == 1 {
			break
		}
		stamp = fmt.Sprintf("%s_%d", base, i)
	}
	for ext, data := range map[string][]byte{"png": pngData, "svg": svgData} {
		if err := os.WriteFile(a.qrFile(stamp, ext), data, 0o640); err != nil {
			_, _ = a.Store.DB.Exec(`DELETE FROM qr_codes WHERE stamp = ?`, stamp)
			return QRItem{}, err
		}
	}
	if err := a.pruneLibrary(); err != nil {
		a.Log.Warn("Bibliothek nicht gekürzt", "error", err)
	}
	return item(stamp, now), nil
}

func item(stamp string, created time.Time) QRItem {
	return QRItem{Stamp: stamp, Label: created.In(Berlin).Format("02.01.2006 15:04:05"),
		PNG: "/api/qr/files/" + stamp + ".png", SVG: "/api/qr/files/" + stamp + ".svg"}
}

// Library liefert die neuesten Codes zuerst.
func (a *App) Library() ([]QRItem, error) {
	rows, err := a.Store.DB.Query(`SELECT stamp, created_at FROM qr_codes ORDER BY created_at DESC, stamp DESC LIMIT ?`, LibrarySize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []QRItem{}
	for rows.Next() {
		var stamp string
		var created int64
		if err := rows.Scan(&stamp, &created); err != nil {
			return nil, err
		}
		out = append(out, item(stamp, time.Unix(created, 0)))
	}
	return out, rows.Err()
}

func (a *App) pruneLibrary() error {
	rows, err := a.Store.DB.Query(`SELECT stamp FROM qr_codes ORDER BY created_at DESC, stamp DESC LIMIT -1 OFFSET ?`, LibrarySize)
	if err != nil {
		return err
	}
	var old []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		old = append(old, s)
	}
	rows.Close()
	for _, s := range old {
		for _, ext := range []string{"png", "svg"} {
			if err := os.Remove(a.qrFile(s, ext)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		if _, err := a.Store.DB.Exec(`DELETE FROM qr_codes WHERE stamp = ?`, s); err != nil {
			return err
		}
	}
	return nil
}
