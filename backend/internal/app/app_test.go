package app

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/config"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/shlink"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/store"
)

func newApp(t *testing.T, now time.Time) *App {
	dir := t.TempDir()
	st, err := store.Open(dir + "/app.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := New(config.Config{DataDir: dir, QRAssetsDir: dir + "/qr", ShlinkSlug: "j", ShlinkDBPath: dir + "/shlink.sqlite",
		UploadTTL: 24 * time.Hour, VisitRetentionMonth: 24}, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	a.Now = func() time.Time { return now }
	if err := a.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestNextRun(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04:05", s, Berlin)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for from, want := range map[string]string{
		"2026-06-15 12:00:00": "2026-06-15 23:00:00",
		"2026-06-15 23:00:00": "2026-06-16 00:01:00",
		"2026-06-16 00:01:00": "2026-06-16 23:00:00",
		"2026-12-31 23:30:00": "2027-01-01 00:01:00",
		"2026-10-24 23:30:00": "2026-10-25 00:01:00", // Tag der Zeitumstellung
		"2026-03-29 00:30:00": "2026-03-29 23:00:00",
	} {
		if got := NextRun(at(from)); !got.Equal(at(want)) {
			t.Errorf("nach %s: %s statt %s", from, got, want)
		}
	}
}

func TestScheduledRunOnlyOnce(t *testing.T) {
	now := time.Date(2026, 6, 16, 0, 1, 0, 0, Berlin)
	a := newApp(t, now)
	for i := 0; i < 2; i++ {
		a.RunScheduled(context.Background(), now)
	}
	var runs, days int
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM job_runs`).Scan(&runs)
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM tracking_days WHERE date = '2026-06-16'`).Scan(&days)
	if runs != 1 || days != 1 {
		t.Fatal(runs, days)
	}
	if ok, _ := a.Store.ClaimJob("scheduled", "2026-06-16T00:01", now); ok {
		t.Fatal("Lauf erneut reservierbar")
	}
}

func TestRetention(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, Berlin)
	a := newApp(t, now)
	db, err := sql.Open("sqlite", a.Cfg.ShlinkDBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE visits (id INTEGER PRIMARY KEY, date DATETIME NOT NULL);
		INSERT INTO visits (date) VALUES ('2024-06-15 09:59:59'), ('2024-06-15 10:00:01'), ('2026-06-01 00:00:00'), ('2020-01-01 00:00:00')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.DB.Exec(`INSERT INTO tracking_days (date) VALUES ('2024-06-14'), ('2024-06-15')`); err != nil {
		t.Fatal(err)
	}
	a.Daily(context.Background())
	var visits, days int
	_ = db.QueryRow(`SELECT COUNT(*) FROM visits`).Scan(&visits)
	_ = a.Store.DB.QueryRow(`SELECT COUNT(*) FROM tracking_days WHERE date < '2026-01-01'`).Scan(&days)
	if visits != 2 || days != 1 {
		t.Fatal(visits, days)
	}
}

func TestCleanupUploads(t *testing.T) {
	now := time.Now()
	a := newApp(t, now)
	a.Now = func() time.Time { return now.Add(-25 * time.Hour) }
	old, err := a.SaveUpload([]byte("alt"))
	if err != nil {
		t.Fatal(err)
	}
	a.Now = func() time.Time { return now }
	fresh, err := a.SaveUpload([]byte("neu"))
	if err != nil {
		t.Fatal(err)
	}
	orphan := a.UploadDir() + "/waise.png"
	if err := os.WriteFile(orphan, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	past := now.Add(-48 * time.Hour)
	if err := os.Chtimes(orphan, past, past); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CleanupUploads(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ReadUpload(old); err == nil {
		t.Fatal("alter Upload noch da")
	}
	if _, err := a.ReadUpload(fresh); err != nil {
		t.Fatal("frischer Upload gelöscht")
	}
	if _, err := os.Stat(orphan); err == nil {
		t.Fatal("verwaiste Datei noch da")
	}
	if _, err := a.ReadUpload("../app"); err == nil {
		t.Fatal("Pfadausbruch")
	}
}

func TestStatistics(t *testing.T) {
	// 01.04.2026 in Berlin
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, Berlin)
	a := newApp(t, now)
	if _, err := a.Store.DB.Exec(`INSERT INTO tracking_days (date) VALUES ('2026-03-10')`); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/visits") {
			_, _ = io.WriteString(w, `{"visitsSummary":{"nonBots":42}}`)
			return
		}
		start, _ := time.Parse(time.RFC3339, r.URL.Query().Get("startDate"))
		end, _ := time.Parse(time.RFC3339, r.URL.Query().Get("endDate"))
		var in []string
		// 22:30 UTC am 31.03. ist in Berlin schon der 01.04.
		for _, v := range []string{"2026-03-20T10:00:00+00:00", "2026-03-31T22:30:00+00:00"} {
			d, _ := time.Parse(time.RFC3339, v)
			if !d.Before(start) && !d.After(end) {
				in = append(in, `{"date":"`+v+`"}`)
			}
		}
		_, _ = io.WriteString(w, `{"visits":{"data":[`+strings.Join(in, ",")+`],"pagination":{"pagesCount":1}}}`)
	}))
	defer srv.Close()
	a.Shlink = shlink.New(srv.URL, "k")

	april, err := a.Statistics(context.Background(), "month", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !april.ShlinkAvailable || april.Total != 42 || april.Today != 1 || april.Period != 1 || len(april.Values) != 30 ||
		april.Values[1] != nil || april.MinMonthOffset != -1 || april.PeriodTitle != "April 2026" {
		t.Fatalf("%+v", april)
	}
	march, _ := a.Statistics(context.Background(), "month", -1)
	if march.Period != 1 || march.Today != 1 || len(march.Values) != 31 || march.Values[8] != nil || march.Values[9] == nil ||
		*march.Values[19] != 1 || *march.Values[30] != 0 {
		t.Fatalf("%+v", march)
	}
	week, _ := a.Statistics(context.Background(), "week", 0)
	if week.PeriodTitle != "29. Mär – 4. Apr 2026" || week.Labels[0] != "So 29.03." || *week.Values[3] != 1 || week.Values[4] != nil ||
		week.MinWeekOffset != -3 || len(week.Periods) != 4 || week.Periods[0].KWLabel != "KW 14" {
		t.Fatalf("%+v", week)
	}
	srv.Close()
	if down, _ := a.Statistics(context.Background(), "month", 0); down.ShlinkAvailable {
		t.Fatal("Ausfall nicht gemeldet")
	}
}
