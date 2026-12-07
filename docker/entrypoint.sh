#!/bin/sh
set -eu

APP=/var/www/html
SECRETS=/run/qr/.env

# .env (z. B. root:root 0600 auf dem Host) als für www-data lesbare Kopie bereitstellen
if [ -f "$SECRETS" ]; then
    install -m 0440 -o root -g www-data "$SECRETS" "$APP_ENV_FILE"
fi

as_www() { setpriv --reuid=www-data --regid=www-data --init-groups "$@"; }

case "$1" in
    php-fpm)
        [ -f "$APP_ENV_FILE" ] || echo "WARNUNG: keine .env unter $SECRETS gemountet" >&2

        # Rechte nach einem Restore aus dem Backup korrigieren
        mkdir -p "$APP/data/uploads" "$APP/data/tmp" "$APP/public/assets/qr"
        chown -R www-data:www-data "$APP/data" "$APP/public/assets/qr"
        chmod 0750 "$APP/data"
        chmod -R u=rwX,go=rX "$APP/public/assets/qr"

        as_www php "$APP/bin/init-db.php"

        # Statische Dateien und nginx-Config an den nginx-Container übergeben.
        # Verzeichnisse werden nie gelöscht, sonst verliert nginx darauf liegende Mounts.
        if [ -d /export/webroot ]; then
            tar -C "$APP/public" --exclude='./assets/qr/*' -cf - . | tar -C /export/webroot -xf -
            (cd /export/webroot && find . -type f ! -path './assets/qr/*') | while IFS= read -r f; do
                [ -e "$APP/public/$f" ] || rm -f "/export/webroot/$f"
            done
        fi
        if [ -d /export/nginx ]; then
            cp /etc/qr/nginx/default.conf /export/nginx/default.conf
        fi
        exec "$@"
        ;;
    cron)
        exec setpriv --reuid=www-data --regid=www-data --init-groups supercronic /etc/qr/crontab
        ;;
    *)
        exec "$@"
        ;;
esac
