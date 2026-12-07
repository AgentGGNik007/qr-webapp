# Migration der alten PHP-App

Der Migrationscode liegt im Backend (`backend/internal/legacy`) und ist Teil des App-Images
(`qr migrate`). So braucht der Server weder Go noch Python. Dieser Ordner enthält den Aufruf.

## Vorbereitung

- Kopie der alten `app.sqlite` aus dem Backup. Liegt daneben eine nicht leere `app.sqlite-wal`,
  zuerst `sqlite3 app.sqlite ".backup kopie.sqlite"` ausführen (das Skript bricht sonst ab).
- Optional der alte Ordner `public/assets/qr/`.
- Die Dateien müssen für UID 1001 lesbar sein (`chmod 644`, Ordner `755`).
- Der Stack läuft (`docker compose ... up -d`).

## Aufruf

```sh
./migrate.sh /pfad/app.sqlite /pfad/assets/qr
```

Das Skript bindet die Quellen nur lesend ein, löscht nichts und kann beliebig oft laufen.

## Was übernommen wird

| Alt | Neu |
|-----|-----|
| `config.discord_invite_url` | `settings.discord_invite_url` (vorhandener Wert bleibt) |
| `config.error_mail_last_sent` | `settings.error_mail_last_sent` |
| `config.footer_git_date_*`, `error_mail_last_url` | entfallen |
| `tracking_days` | `tracking_days` |
| `qr_<datum>.png/.svg` | Kopie ins Asset-Verzeichnis, Eintrag in `qr_codes` |
| Kurzlink (nie in der App-DB) | wird in Shlink angelegt: `SHLINK_SLUG` → `PUBLIC_BASE_URL/join/` |

Weitere Kurzcodes: `docker compose ... run --rm app migrate --slugs j,abc`.
Ein vorhandener Slug mit anderem Ziel wird nur gemeldet, nicht geändert.

QR-Dateien werden kopiert statt neu erzeugt: die Logos der alten Codes wurden nach dem
Speichern gelöscht und lassen sich nicht wiederherstellen. Alte SVGs enthalten deshalb kein Logo.

Besuchszahlen liegen in Shlink, nicht in der App-DB. Sie bleiben nur erhalten, wenn die alte
Shlink-Datenbank vor dem ersten Start nach `/opt/qr-stack/shlink/database.sqlite` kopiert wird.
