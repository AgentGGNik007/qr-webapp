// Kommando qr: Webdienst, Passwort-Hash, Migration und Healthcheck.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/AgentGGNik007/qr-webapp/backend/internal/app"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/auth"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/config"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/legacy"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/store"
	"github.com/AgentGGNik007/qr-webapp/backend/internal/web"
)

// Beim Image-Build per -ldflags gesetzt
var (
	version   = "dev"
	buildDate = ""
)

const usage = `Aufruf: qr <kommando>
  serve                 Webdienst starten (Standard)
  hash-password         argon2id-Hash für FIRST_ADMIN_PASSWORD_HASH (Passwort über stdin)
  migrate               Daten der alten PHP-App übernehmen und Kurzlinks anlegen (-h für Optionen)
  healthcheck           Prüft den laufenden Dienst`

func main() {
	cmd, args := "serve", []string{}
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "hash-password":
		err = hashPassword(os.Stdin, os.Stdout)
	case "migrate":
		err = migrate(args)
	case "healthcheck":
		err = healthcheck()
	default:
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

func open(cfg config.Config) (*app.App, error) {
	st, err := store.Open(filepath.Join(cfg.DataDir, "app.sqlite"))
	if err != nil {
		return nil, fmt.Errorf("Datenbank: %w", err)
	}
	a := app.New(cfg, st, slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	return a, a.EnsureDirs()
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return err
	}
	a, err := open(cfg)
	if err != nil {
		return err
	}
	defer a.Store.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	site := web.New(a, web.Frontend(), web.Info{Version: version, BuildDate: buildDate})
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           site.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      180 * time.Second, // Freistellung braucht auf der CPU etwas
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
		// Fehlerlog von net/http enthält Client-Adressen
		ErrorLog: slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelError),
	}
	go a.Scheduler(ctx)
	go site.RunSweeper(ctx)
	errs := make(chan error, 1)
	go func() { errs <- srv.ListenAndServe() }()
	a.Log.Info("Dienst gestartet", "version", version, "listen", cfg.Listen)
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}

func hashPassword(in io.Reader, out io.Writer) error {
	fmt.Fprintln(os.Stderr, "Passwort eingeben und mit Enter bestätigen (die Eingabe ist sichtbar):")
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	pw := strings.TrimRight(line, "\r\n")
	if len([]rune(pw)) < 12 {
		return errors.New("das Passwort muss mindestens 12 Zeichen lang sein")
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	// Einfache Anführungszeichen: sonst interpretiert Compose die $-Zeichen
	fmt.Fprintf(out, "FIRST_ADMIN_PASSWORD_HASH='%s'\n", hash)
	return nil
}

func migrate(args []string) error {
	fl := flag.NewFlagSet("migrate", flag.ContinueOnError)
	oldDB := fl.String("old-db", "", "alte app.sqlite (wird nur gelesen)")
	oldQR := fl.String("old-qr", "", "alter Ordner public/assets/qr")
	slugs := fl.String("slugs", "", "Kurzcodes, kommagetrennt (Standard: SHLINK_SLUG)")
	skipShlink := fl.Bool("skip-shlink", false, "keine Kurzlinks anlegen")
	if err := fl.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	a, err := open(cfg)
	if err != nil {
		return err
	}
	defer a.Store.Close()
	o := legacy.Options{OldDB: *oldDB, OldQRDir: *oldQR, Target: cfg.JoinURL(), QRText: cfg.QRContent()}
	if !*skipShlink {
		if cfg.ShlinkAPIKey == "" {
			return errors.New("SHLINK_API_KEY fehlt")
		}
		o.Shlink, o.Slugs = a.Shlink, []string{cfg.ShlinkSlug}
		if *slugs != "" {
			o.Slugs = strings.Split(*slugs, ",")
		}
	}
	report, err := legacy.Run(context.Background(), a, o)
	fmt.Print(report.String())
	if err != nil {
		return err
	}
	if report.Failed() {
		return errors.New("Migration mit Fehlern beendet")
	}
	return nil
}

func healthcheck() error {
	listen := os.Getenv("LISTEN")
	if listen == "" {
		listen = ":8080"
	}
	_, port, _ := strings.Cut(listen, ":")
	res, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://127.0.0.1:" + port + "/healthz.txt")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return nil
}
