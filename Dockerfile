# syntax=docker/dockerfile:1
# App-Image: Go-Dienst mit eingebettetem Frontend, statisch, ohne Shell, nicht root.

FROM node:24-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY docs/rechtstexte/ ../docs/rechtstexte/
COPY frontend/ ./
RUN npm run build

FROM golang:1.27-alpine AS backend
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/ ./
COPY --from=frontend /src/frontend/dist/ internal/web/dist/
ARG APP_VERSION=dev
ARG APP_BUILD_DATE=
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${APP_VERSION} -X main.buildDate=${APP_BUILD_DATE}" -o /out/qr ./cmd/qr
# Leere Datenverzeichnisse, damit neue Volumes die richtigen Rechte erben
RUN mkdir -p /out/fs/data /out/fs/qr-assets /out/fs/shlink

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=backend /out/qr /usr/local/bin/qr
# UID 1001 wie Shlink: beide teilen sich die Shlink-Datenbank (Löschfrist für Besuche)
COPY --from=backend --chown=1001:0 /out/fs/ /
ENV TZ=Europe/Berlin
USER 1001:0
EXPOSE 8080
HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=4 CMD ["/usr/local/bin/qr", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/qr"]
CMD ["serve"]
