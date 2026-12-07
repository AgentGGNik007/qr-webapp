# syntax=docker/dockerfile:1
FROM composer:2 AS composer

FROM php:8.3.37-fpm-trixie

ARG REMBG_VERSION=2.0.89
ARG ONNXRUNTIME_VERSION=1.32.0
ARG SUPERCRONIC_VERSION=v0.2.52
ARG SUPERCRONIC_SHA1=ceb24d8f00dd413eae87e7ff0b3b10d065acbf98
ARG U2NET_MD5=60024c5c889badc19c04ad937298a77b

# pdo_sqlite, mbstring, curl und fileinfo sind im Basis-Image bereits enthalten
RUN set -eux; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        libpng-dev libjpeg62-turbo-dev libfreetype6-dev libzip-dev \
        librsvg2-bin python3 python3-venv curl unzip; \
    docker-php-ext-configure gd --with-jpeg --with-freetype; \
    docker-php-ext-install -j"$(nproc)" gd zip; \
    apt-get clean; \
    rm -rf /var/lib/apt/lists/*

# rembg + onnxruntime in eigener venv, u2net-Modell fest im Image
ENV U2NET_HOME=/opt/rembg/models \
    REMBG_PYTHON=/opt/rembg/venv/bin/python \
    ORT_DISABLE_TELEMETRY=1
RUN set -eux; \
    python3 -m venv /opt/rembg/venv; \
    /opt/rembg/venv/bin/pip install --no-cache-dir \
        "rembg[cpu]==${REMBG_VERSION}" "onnxruntime==${ONNXRUNTIME_VERSION}"; \
    mkdir -p "$U2NET_HOME/models/u2net"; \
    curl -fsSL -o "$U2NET_HOME/models/u2net/u2net.onnx" \
        https://github.com/danielgatis/rembg/releases/download/v0.0.0/u2net.onnx; \
    echo "${U2NET_MD5}  $U2NET_HOME/models/u2net/u2net.onnx" | md5sum -c -; \
    chmod -R a+rX /opt/rembg

# Cron-Runner (nur amd64)
RUN set -eux; \
    curl -fsSL -o /usr/local/bin/supercronic \
        "https://github.com/aptible/supercronic/releases/download/${SUPERCRONIC_VERSION}/supercronic-linux-amd64"; \
    echo "${SUPERCRONIC_SHA1}  /usr/local/bin/supercronic" | sha1sum -c -; \
    chmod 0755 /usr/local/bin/supercronic

RUN mv "$PHP_INI_DIR/php.ini-production" "$PHP_INI_DIR/php.ini"
COPY docker/php.ini "$PHP_INI_DIR/conf.d/zz-qr.ini"
COPY docker/fpm-pool.conf /usr/local/etc/php-fpm.d/zz-qr.conf

WORKDIR /var/www/html

COPY --from=composer /usr/bin/composer /usr/local/bin/composer
COPY composer.json composer.lock ./
RUN composer install --no-dev --no-interaction --no-progress --prefer-dist --optimize-autoloader \
    && rm -rf /usr/local/bin/composer /root/.composer

COPY bin/ bin/
COPY cron/ cron/
COPY includes/ includes/
COPY public/ public/
COPY docker/nginx/default.conf /etc/qr/nginx/default.conf
COPY docker/crontab /etc/qr/crontab
COPY --chmod=0755 docker/entrypoint.sh /usr/local/bin/qr-entrypoint

RUN mkdir -p data public/assets/qr && chmod -R a+rX /var/www/html /etc/qr

# Testlauf als www-data: prüft rembg und kompiliert den Numba-Cache vor
RUN set -eux; \
    install -d -o www-data -g www-data /opt/rembg/numba; \
    php -r '$i=imagecreatetruecolor(64,64); imagepng($i, "/tmp/in.png");'; \
    setpriv --reuid=www-data --regid=www-data --init-groups \
        "$REMBG_PYTHON" bin/rembg-remove.py /tmp/in.png /tmp/out.png; \
    test -s /tmp/out.png; \
    rm -f /tmp/in.png /tmp/out.png

ARG APP_VERSION=dev
ARG APP_BUILD_DATE=
ENV APP_VERSION=${APP_VERSION} \
    APP_BUILD_DATE=${APP_BUILD_DATE} \
    APP_ENV_FILE=/run/app.env \
    TZ=Europe/Berlin

ENTRYPOINT ["qr-entrypoint"]
CMD ["php-fpm"]
