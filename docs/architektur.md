# Architektur

```
Browser ── Traefik (TLS, HSTS) ─┬─ qr.framenode.net ─────┐
                                ├─ admin.framenode.net ──┤→ app:8080 (Go + React)
                                └─ shlink.qr.framenode.net → shlink:8080
app ── internes Netz ── rembg:8000 (Python, ohne Internet)
app ── ausgehend ── discord.com, accounts.google.com, Mailserver :587
```

## Was der Reverse-Proxy tun muss

| Host | Pfade | Ziel (Netz `proxy`) |
|------|-------|---------------------|
| `qr.framenode.net` | alle | `app:8080` |
| `admin.framenode.net` | alle | `app:8080` |
| `shlink.qr.framenode.net` | alle | `shlink:8080` |

- Den `Host`-Header unverändert weitergeben: Die App trennt öffentlich und Admin danach.
- HSTS am Proxy setzen. Alle übrigen Sicherheits-Header kommen von der App.
- `X-Forwarded-For` setzt Traefik selbst; die App nutzt den letzten Eintrag nur für Rate-Limits
  im Arbeitsspeicher.
- Keine Access-Logs mit Client-IP einschalten.
- `shlink` hat auch die REST-API unter `/rest`. Sie ist durch den API-Key geschützt; wer sie
  nicht von außen braucht, kann `/rest` am Proxy sperren (die App nutzt das interne Netz).

## Routen der App

| Domain | Route | Zugang |
|--------|-------|--------|
| beide | `/datenschutz/`, `/healthz.txt`, `/assets/*`, `/api/meta` | öffentlich |
| öffentlich | `/join/`, `/hinweis/`, `/` (301 → `/datenschutz/`) | öffentlich |
| Admin | `/login/`, `/auth/*`, `/invite/<token>` | Anmeldung |
| Admin | `/einladungen/`, `/api/invitations` | `first_admin` und `admin` |
| Admin | `/dashboard/`, `/bib/`, `/interessensabwaegung/`, übrige `/api/*` | nur `admin` |

Die Seitengerüste sind statisch; geschützt werden die Daten serverseitig an der API.
Der Text der Interessenabwägung liegt im Frontend-Bündel und ist (wie im öffentlichen Repo) lesbar.

## Entscheidungen

| Thema | Entscheidung | Grund |
|-------|--------------|-------|
| Frontend | ins Go-Binary eingebettet | ein Image, kein nginx, Header an einer Stelle |
| Scheduler | im Go-Dienst, `job_runs` gegen Doppelläufe | kein zweiter Container |
| Passwort-Hash | argon2id, 64 MiB, 3 Durchläufe | speicherhart, aktueller Standard |
| Sitzung | JWT HS256 im `__Host-`-Cookie, Tabelle `sessions` | Logout serverseitig wirksam |
| SameSite | `Lax` | `Strict` verlöre das Cookie beim Rücksprung von Google |
| CSRF | `Origin` muss der Admin-Domain entsprechen | ohne Zusatz-Token |
| SVG und Farbprofile | im rembg-Container | App-Image bleibt statisch ohne Systembibliotheken |
| Löschfrist Shlink | SQL gegen die Shlink-DB, täglich | Shlink kennt keine Frist |
| UID 1001 | App wie Shlink | gemeinsamer Schreibzugriff auf die Shlink-DB |

## Datenbank der App (`data/app.sqlite`, WAL, Foreign Keys)

Schema: `backend/internal/store/migrations/`, wird beim Start angewendet.

| Tabelle | Inhalt |
|---------|--------|
| `settings` | Invite-URL, Zeitpunkt der letzten Warnmail |
| `tracking_days` | erfasste Tage (24 Monate) |
| `admins` | E-Mail, Anlage, letzte Anmeldung |
| `invitations` | E-Mail, Token-Hash, Ablauf, Versand, Einlösung |
| `sessions` | aktive Sitzungen |
| `uploads` | temporäre Logos |
| `qr_codes` | Bibliothek (10 neueste) |
| `job_runs` | ausgeführte geplante Läufe |

### Altes Schema (nie im Repo, aus dem Code abgeleitet)

`config(key TEXT PRIMARY KEY, value TEXT NOT NULL)` und
`tracking_days(date TEXT PRIMARY KEY, created_at TEXT)`.

## Was die App selbst löscht

- temporäre Logos nach `UPLOAD_TTL` (Standard 24 h),
- QR-Dateien jenseits der 10 neuesten (wie bisher),
- Shlink-Besuche und `tracking_days` älter als `VISIT_RETENTION_MONTHS`,
- Einladungen 30 Tage nach Annahme oder Ablauf (Admin-Konten bleiben),
- abgelaufene Sitzungen und alte `job_runs`,
- Rate-Limit-Einträge mit IP-Adressen aus dem Arbeitsspeicher (alle 5 Minuten).

Die Gesamtzahl „Scans gesamt“ bleibt auch nach dem Löschen alter Besuche stehen
(Shlink führt dafür eigene Zähler ohne Zeitstempel).
