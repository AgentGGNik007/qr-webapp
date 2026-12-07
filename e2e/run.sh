#!/bin/bash
# Startet den vollständigen Stack mit den lokalen Images, migriert Testdaten und führt Playwright aus.
# Aufruf: e2e/run.sh [<image-tag>]   (Images ghcr.io/agentggnik007/qr-webapp[-rembg]:<tag>)
# Alles liegt in einem neuen Ordner unter /tmp; am Ende werden nur die Testcontainer beendet.
set -euo pipefail
cd "$(dirname "$0")/.."

export QR_VERSION=${1:-local}
export QR_STACK_DIR=$(mktemp -d "${E2E_BASE:-/tmp}/qr-e2e.XXXXXX")
export E2E_PASSWORD="test-$(openssl rand -hex 12)"
APP_IMAGE=ghcr.io/agentggnik007/qr-webapp:$QR_VERSION
echo "Testordner: $QR_STACK_DIR"

mkdir -p "$QR_STACK_DIR"/{data,qr-assets,shlink,certs,out/screenshots,old/qr}
chmod 755 "$QR_STACK_DIR"
openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=mailpit -addext subjectAltName=DNS:mailpit \
    -keyout "$QR_STACK_DIR/certs/mail.key" -out "$QR_STACK_DIR/certs/mail.crt" 2>/dev/null
chmod 755 "$QR_STACK_DIR"/{data,qr-assets,shlink,certs,old,old/qr,out,out/screenshots}; chmod 644 "$QR_STACK_DIR"/certs/*

KEY=$(openssl rand -hex 32)
HASH=$(printf '%s\n' "$E2E_PASSWORD" | docker run --rm -i --network none "$APP_IMAGE" hash-password 2>/dev/null)
# Aus der Vorlage erzeugen, damit .env.example mitgeprüft wird
sed -e "s|^QR_VERSION=.*|QR_VERSION=$QR_VERSION|" \
    -e "s|^SHLINK_INITIAL_API_KEY=.*|SHLINK_INITIAL_API_KEY=$KEY|" \
    -e "s|^SHLINK_API_KEY=.*|SHLINK_API_KEY=$KEY|" \
    -e "s|^DISCORD_GUILD_ID=.*|DISCORD_GUILD_ID=1364171332778070018|" \
    -e "s|^FIRST_ADMIN_USER=.*|FIRST_ADMIN_USER=bootstrap|" \
    -e "s|^GOOGLE_CLIENT_ID=.*|GOOGLE_CLIENT_ID=test-client|" \
    -e "s|^GOOGLE_CLIENT_SECRET=.*|GOOGLE_CLIENT_SECRET=test-secret|" \
    -e "s|^JWT_SECRET=.*|JWT_SECRET=$(openssl rand -hex 32)|" \
    -e "s|^SMTP_USER=.*|SMTP_USER=qr@example.test|" \
    -e "s|^SMTP_PASSWORD=.*|SMTP_PASSWORD=test|" \
    -e "s|^SMTP_FROM=.*|SMTP_FROM=qr@example.test|" \
    -e "s|^NOTIFY_EMAIL=.*|NOTIFY_EMAIL=warnung@example.test|" \
    -e "/^FIRST_ADMIN_PASSWORD_HASH=/d" \
    deploy/.env.example > "$QR_STACK_DIR/.env"
echo "$HASH" >> "$QR_STACK_DIR/.env"

compose() { docker compose --env-file "$QR_STACK_DIR/.env" -f deploy/compose.yml -f e2e/compose.e2e.yml -p qr-e2e "$@"; }
finish() {
    status=$?
    compose logs --no-color > "$QR_STACK_DIR/out/logs.txt" 2>&1 || true
    compose --profile test down --timeout 10 >/dev/null 2>&1 || true
    echo "Ergebnisse: $QR_STACK_DIR/out (Exit $status)"
}
trap finish EXIT

compose up -d --wait --wait-timeout 240

echo "== Migration mit Testdaten (zweimal, muss idempotent sein)"
python3 - "$QR_STACK_DIR/old/app.sqlite" <<'PY'
import sqlite3, sys
db = sqlite3.connect(sys.argv[1])
db.executescript("""
CREATE TABLE config (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE tracking_days (date TEXT PRIMARY KEY, created_at TEXT);
INSERT INTO config VALUES ('error_mail_last_url', 'https://discord.gg/alt');
INSERT INTO tracking_days VALUES (date('now', '-40 days'), NULL), (date('now', '-1 day'), datetime('now'));
""")
db.commit()
PY
chmod 644 "$QR_STACK_DIR/old/app.sqlite"
before=$(sha256sum "$QR_STACK_DIR/old/app.sqlite")
for run in 1 2; do
    COMPOSE_FILE="$PWD/deploy/compose.yml" compose run --rm -T --no-deps \
        -v "$QR_STACK_DIR/old/app.sqlite:/old/app.sqlite:ro" app migrate --old-db /old/app.sqlite | tee "$QR_STACK_DIR/out/migration-$run.txt"
done
[ "$before" = "$(sha256sum "$QR_STACK_DIR/old/app.sqlite")" ]
grep -Eq '^Kurzlinks +1 +1 +0 +0' "$QR_STACK_DIR/out/migration-1.txt"
grep -Eq '^Kurzlinks +1 +0 +1 +0' "$QR_STACK_DIR/out/migration-2.txt"

echo "== Playwright"
compose run --rm -T runner

echo "== Shlink speichert weder IP noch User-Agent noch Referrer"
shlinkdb="$QR_STACK_DIR/shlink/database.sqlite"
python3 - "$shlinkdb" <<'PY'
import sqlite3, sys
db = sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True)
total, personal = db.execute("""SELECT COUNT(*), SUM(COALESCE(remote_addr,'') <> '' OR COALESCE(user_agent,'') <> ''
    OR COALESCE(referer,'') <> '' OR visit_location_id IS NOT NULL) FROM visits""").fetchone()
print(f"Besuche: {total}, mit personenbezogenen Feldern: {personal or 0}")
sys.exit(0 if total > 0 and not personal else 1)
PY

echo "== Löschfrist gegen die echte Shlink-Datenbank"
compose run --rm -T --user 0 --no-deps --entrypoint php shlink -r '
    $d = new PDO("sqlite:/etc/shlink/data/database.sqlite");
    $d->exec("INSERT INTO visits (date, type, potential_bot, short_url_id) SELECT \"2020-01-01 00:00:00\", \"valid_short_url\", 0, id FROM short_urls LIMIT 1");'
old() { python3 -c 'import sqlite3,sys; print(sqlite3.connect(f"file:{sys.argv[1]}?mode=ro", uri=True).execute("SELECT COUNT(*) FROM visits WHERE date < \"2021-01-01\"").fetchone()[0])' "$shlinkdb"; }
[ "$(old)" = 1 ]
compose restart app >/dev/null
compose up -d --wait --wait-timeout 60 >/dev/null
for _ in $(seq 20); do [ "$(old)" = 0 ] && break; sleep 1; done
echo "alte Besuche nach Neustart: $(old)"
[ "$(old)" = 0 ]
compose exec -T shlink shlink short-url:list >/dev/null

echo "== rembg: kein Internet, keine Ports"
rembg=$(compose ps -q rembg)
[ "$(docker port "$rembg" | wc -l)" = 0 ]
compose exec -T rembg /venv/bin/python -c 'import socket,sys
try: socket.create_connection(("1.1.1.1", 443), 3); sys.exit(1)
except OSError: print("kein ausgehender Zugriff")'
docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' | tee "$QR_STACK_DIR/out/speicher.txt"

echo "== Logs ohne IPs, Adressen und Tokens"
compose logs --no-color app rembg shlink > "$QR_STACK_DIR/out/logs-app.txt" 2>&1
clients=$(docker network inspect qr-e2e-proxy -f '{{range .Containers}}{{.IPv4Address}} {{end}}' | tr ' ' '\n' | cut -d/ -f1 | grep . )
runnernet=$(docker network inspect qr-e2e-proxy -f '{{(index .IPAM.Config 0).Subnet}}' | cut -d. -f1-2)
leak=0
for pattern in '@example\.test' '/invite/[A-Za-z0-9_-]{20,}' "$KEY" "${runnernet//./\\.}\.[0-9]+\.[0-9]+"; do
    if grep -E -- "$pattern" "$QR_STACK_DIR/out/logs-app.txt" | head -3 | grep .; then
        echo "FUND für Muster: ${pattern:0:20}"; leak=1
    fi
done
[ "$leak" = 0 ]
echo "alles bestanden"
