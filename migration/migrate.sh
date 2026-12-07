#!/bin/sh
# Übernimmt die Daten der alten PHP-App in den laufenden Stack und legt den Kurzlink an.
# Aufruf: ./migrate.sh /pfad/zur/app.sqlite [/pfad/zum/alten/assets/qr]
# Die alten Dateien werden nur lesend eingebunden. Mehrfaches Ausführen ist unschädlich.
set -eu

STACK=${QR_STACK_DIR:-/opt/qr-stack}
COMPOSE=${COMPOSE_FILE:-$(dirname "$0")/../deploy/compose.yml}

[ $# -ge 1 ] && [ -f "$1" ] || { echo "Aufruf: $0 <app.sqlite> [<qr-ordner>]" >&2; exit 2; }
db=$(realpath "$1")
set -- "${2:-}"

if [ -n "$1" ]; then
    qr=$(realpath "$1")
    exec docker compose --env-file "$STACK/.env" -f "$COMPOSE" run --rm \
        -v "$db:/old/app.sqlite:ro" -v "$qr:/old/qr:ro" app migrate --old-db /old/app.sqlite --old-qr /old/qr
fi
exec docker compose --env-file "$STACK/.env" -f "$COMPOSE" run --rm \
    -v "$db:/old/app.sqlite:ro" app migrate --old-db /old/app.sqlite
