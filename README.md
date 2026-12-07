# QR-Webapp

Eine datenschutzkonforme Web-Applikation zur Verwaltung, Analyse und Bereitstellung von QR-Codes für Community-Events.

## Projektbeschreibung

Die QR-Webapp wurde entwickelt um die Reichweite von Community-Veranstaltungen anonym messbar zu machen. Besucher scannen einen QR-Code, werden über einen getrackten Redirect zu einem Discord-Server weitergeleitet und die Scan-Statistiken werden datenschutzkonform ausgewertet.

## Features

- **QR-Code Generator** – Wizard-basierte Erstellung mit individuellen Farben, Logo-Einbettung mit freier Positionierung und KI-Hintergrundentfernung
- **QR-Bibliothek** – Verwaltung der letzten 10 generierten QR-Codes mit Download (PNG/SVG)
- **Statistik-Dashboard** – Interaktive Auswertung mit Monats- und Wochenansicht, Vergleichsfunktion
- **Discord Invite URL** – Verwaltung mit Guild-ID Validierung via Discord API
- **E-Mail-Benachrichtigung** – Zentralisierter 24h URL-gebundener Cooldown bei ungültigem Invite-Link
- **Zero Trust Zugriff** – Administrationsoberfläche gesichert via Cloudflare Zero Trust (Google OIDC)
- **Datenschutzkonform** – Keine personenbezogenen Daten in Logs, DSGVO-konformes Design

## Tech-Stack

- **Backend:** PHP 8.3, SQLite, Composer
- **Frontend:** Vanilla JS, Chart.js 4.4.1, CSS Custom Properties (4 Themes, WCAG AAA)
- **Server:** Docker (nginx + PHP-FPM) hinter Traefik, Contabo VDS
- **Tracking:** Shlink (selbstgehostet, Docker) mit anonymisiertem Link-Tracking
- **Sicherheit:** Cloudflare Proxy, Zero Trust (Google OIDC), HSTS, Security-Header
- **E-Mail:** PHPMailer + Brevo SMTP
- **KI:** rembg (Python, CPU) für Hintergrundentfernung
- **Konvertierung:** rsvg-convert für SVG→PNG

## QR-Code Generator Wizard

1. **Hintergrundfarbe** wählen
2. **Vordergrundfarbe** wählen
3. **Logo** optional hochladen (PNG oder SVG, max 2MB)
4. **Hintergrund entfernen** – KI-basierte Hintergrundentfernung (optional)
5. **Logo positionieren** – Drag & Drop auf Vorschau-QR, Größen-Slider, gesperrte Zonen sichtbar
6. **Vorschau** – fertiger QR-Code mit allen Einstellungen
7. **Übernehmen** – QR-Code wird gespeichert

## Discord Invite URL Validierung

Die URL wird nicht nur auf Erreichbarkeit geprüft, sondern verifiziert über die Discord API ob der Link auf den korrekten Server (Guild-ID) zeigt. Bei Fehler wird eine E-Mail verschickt – maximal einmal pro 24 Stunden pro URL.

## Architektur
```
Browser → Cloudflare Proxy → Traefik → nginx → PHP-FPM
                ↓
         Zero Trust (nur /zero-trust/*)
                ↓
         Shlink (Docker) → Statistik
```

## Routen

| Pfad | Zugang |
|------|--------|
| `/` | 301 → `/datenschutz/` |
| `/datenschutz/` | Öffentlich |
| `/join/` | Öffentlich |
| `/healthz.txt` | Öffentlich |
| `/zero-trust/dashboard/` | Zero Trust |
| `/zero-trust/bib/` | Zero Trust |
| `/zero-trust/interessensabwaegung/` | Zero Trust |
| `/zero-trust/api/*` | Zero Trust |

## Datenschutz

- Keine IP-Adressen oder personenbezogene Daten in Server-Logs
- Shlink mit `ANONYMIZE_REMOTE_ADDR=true`
- Rechtsgrundlage: Art. 6 Abs. 1 lit. f DSGVO
- AV-Verträge mit Contabo und Cloudflare

## Deployment

Das Image `ghcr.io/agentggnik007/qr-webapp` enthält den gesamten Code, rembg samt u2net-Modell und den Cron-Runner (nur `linux/amd64`, ca. 2 GB). Auf dem Server braucht es nur `docker-compose.yml` und `/opt/qr-stack`.

### Voraussetzungen

- Docker mit Compose ab v2.20
- Externes Netz `traefik` und Traefik mit Entrypoint `websecure`, Certresolver `letsencrypt` und Middleware `cf-allowlist@file`
- DNS für `qr.framenode.net` und `shlink.qr.framenode.net`

### Datenlayout

| Pfad | Inhalt | Eigentümer (setzt der Stack beim Start) |
|------|--------|------------|
| `/opt/qr-stack/.env` | alle Secrets, muss vor dem Start existieren | beliebig, z. B. `root:root 0600` |
| `/opt/qr-stack/data/` | `app.sqlite`, `uploads/`, `tmp/` | UID 33 (www-data) |
| `/opt/qr-stack/qr-assets/` | generierte QR-Codes | UID 33 |
| `/opt/qr-stack/shlink/` | `database.sqlite` sowie Shlink-Cache und -Logs | UID 1001 |

### `.env`

```
SMTP_HOST=
SMTP_PORT=587
SMTP_USER=
SMTP_PASS=
SMTP_FROM=
SMTP_FROM_NAME=
NOTIFY_EMAIL=
SHLINK_API_KEY=
SHLINK_SHORT_URL=https://shlink.qr.framenode.net/j
DISCORD_GUILD_ID=
SHLINK_INITIAL_API_KEY=
```

Port 465 nutzt SMTPS, jeder andere Port STARTTLS. `SHLINK_INITIAL_API_KEY` wirkt nur bei einer leeren Shlink-Datenbank. Nach Änderungen an der `.env`: `up -d --force-recreate`.

### Start und Update

```bash
docker compose --env-file /opt/qr-stack/.env pull
docker compose --env-file /opt/qr-stack/.env up -d
```

`--env-file` ist nötig, weil Compose daraus `SHLINK_INITIAL_API_KEY` liest. Eine bestimmte Version: `QR_VERSION=1.0.0` voranstellen (Standard `latest`).

Beim Start legt der FPM-Container fehlende Tabellen an (`CREATE TABLE IF NOT EXISTS`), bestehende Daten bleiben unverändert. Statische Dateien und nginx-Config übergibt er über Volumes an nginx.

### Umzug vom alten Server-Setup

1. Alte Container stoppen und entfernen (gleiche Containernamen).
2. Sichern, dann kopieren. Shlink migriert die Datenbank beim ersten Start, ein Zurück gibt es nur über das Backup.

| Alt | Neu |
|-----|-----|
| `/var/www/qr-webapp/config/.env` (+ `SHLINK_INITIAL_API_KEY`) | `/opt/qr-stack/.env` |
| `/var/www/qr-webapp/data/` | `/opt/qr-stack/data/` |
| `/var/www/qr-webapp/public/assets/qr/` | `/opt/qr-stack/qr-assets/` |
| `/opt/shlink/data/database.sqlite` | `/opt/qr-stack/shlink/database.sqlite` |

3. Alte Crontab-Einträge von `www-data` entfernen, sonst laufen die Jobs doppelt.

### Cron-Jobs

Der Container `qr-webapp-cron` führt sie mit [supercronic](https://github.com/aptible/supercronic) als `www-data` in der Zeitzone Europe/Berlin aus (`docker/crontab`). Auf dem Host ist nichts einzurichten.

| Zeit | Skript |
|------|--------|
| 23:00 | `cron/check-invite.php` |
| 00:01 | `cron/new-day.php` |

```bash
docker logs qr-webapp-cron
docker exec -u www-data qr-webapp-cron php /var/www/html/cron/new-day.php   # manuell
```

Verpasste Läufe (Container aus) werden nicht nachgeholt.

### Release

Ein Tag `v*` auf GitHub baut das Image, testet rembg offline und pusht `:<version>` und `:latest` (Vorabversionen wie `v1.0.0-rc1` ohne `:latest`).

```bash
git tag v1.0.0 && git push origin v1.0.0
```

Nach dem ersten Push einmalig prüfen, dass das Package öffentlich ist (GitHub → Packages → qr-webapp → Package settings → Change visibility).

### Lokal bauen und testen

```bash
mkdir -p /tmp/qr-stack && touch /tmp/qr-stack/.env   # mit Testwerten füllen
docker network create traefik
QR_STACK_DIR=/tmp/qr-stack docker compose -f docker-compose.yml -f docker-compose.build.yml \
  --env-file /tmp/qr-stack/.env up -d --build
```

### Logs und Datenschutz

nginx loggt ohne IP, User-Agent und Query-String; sein Error-Log ist abgeschaltet, weil es immer die Client-IP enthält. PHP-Fehler stehen in `docker logs qr-webapp-fpm`. Die Telemetrie von onnxruntime ist deaktiviert. Das Log-Verhalten von Traefik wird nicht durch diesen Stack gesteuert.

## Verantwortlicher

**Niklas Rühl** – [datenschutz@framenode.net](mailto:datenschutz@framenode.net)
