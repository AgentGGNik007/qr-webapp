package legacy

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/app"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/config"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/shlink"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/store"
)

// Schema wie in der alten App (includes/schema.php)
const oldSchema = `
CREATE TABLE config (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE tracking_days (date TEXT PRIMARY KEY, created_at TEXT);
INSERT INTO config VALUES ('discord_invite_url', 'https://discord.gg/testcode'), ('error_mail_last_sent', '1700000000'),
  ('footer_git_date_cache', 'x'), ('error_mail_last_url', 'https://discord.gg/alt');
INSERT INTO tracking_days VALUES ('2026-03-01', NULL), ('2026-03-02', '2026-03-02 00:01:00'), ('kaputt', NULL);`

func TestRun(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "alt.sqlite")
	old, err := sql.Open("sqlite", oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(oldSchema); err != nil {
		t.Fatal(err)
	}
	old.Close()
	before, _ := os.ReadFile(oldPath)

	oldQR := filepath.Join(dir, "oldqr")
	_ = os.Mkdir(oldQR, 0o700)
	for _, n := range []string{"qr_20260318_101958.png", "qr_20260318_101958.svg", "qr_20260321_134220.png", "README"} {
		_ = os.WriteFile(filepath.Join(oldQR, n), []byte(n), 0o600)
	}

	slugs := map[string]string{"abweichend": "https://example.test/anders"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(401)
			return
		}
		if r.Method == http.MethodPost {
			var in struct{ LongURL, CustomSlug, Title string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Title == "" {
				t.Error("ohne Titel würde Shlink das Ziel abrufen")
			}
			slugs[in.CustomSlug] = in.LongURL
			_, _ = io.WriteString(w, `{}`)
			return
		}
		code := strings.TrimPrefix(r.URL.Path, "/rest/v3/short-urls/")
		long, ok := slugs[code]
		if !ok {
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"shortCode": code, "longUrl": long})
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(dir, "neu", "app.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := app.New(config.Config{DataDir: filepath.Join(dir, "neu"), QRAssetsDir: filepath.Join(dir, "assets")}, st,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := a.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	opts := Options{OldDB: oldPath, OldQRDir: oldQR, Shlink: shlink.New(srv.URL, "k"), Slugs: []string{"j", "abweichend"},
		Target: "https://qr.example.test/join/", QRText: "https://s.example.test/j"}

	first, err := Run(context.Background(), a, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + first.String())
	if first.Settings != (Count{Read: 4, Written: 2, Skipped: 2}) || first.Days != (Count{Read: 3, Written: 2, Errors: 1}) ||
		first.QRCodes != (Count{Read: 2, Written: 1, Errors: 1}) || first.Slugs != (Count{Read: 2, Written: 1, Skipped: 1}) {
		t.Fatalf("%+v", first)
	}
	if slugs["j"] != "https://qr.example.test/join/" || slugs["abweichend"] != "https://example.test/anders" {
		t.Fatal(slugs)
	}
	if !strings.Contains(first.String(), "Abweichung") {
		t.Fatal("Abweichung nicht gemeldet")
	}

	second, err := Run(context.Background(), a, opts)
	if err != nil {
		t.Fatal(err)
	}
	if second.Settings.Written+second.Days.Written+second.QRCodes.Written+second.Slugs.Written != 0 {
		t.Fatalf("nicht idempotent: %+v", second)
	}
	lib, _ := a.Library()
	if len(lib) != 1 || lib[0].Label != "18.03.2026 10:19:58" {
		t.Fatalf("%+v", lib)
	}
	after, _ := os.ReadFile(oldPath)
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("alte Datenbank verändert")
	}
	if extra, _ := filepath.Glob(oldPath + "-*"); len(extra) != 0 {
		t.Fatal("Nebendateien am Original", extra)
	}
}
