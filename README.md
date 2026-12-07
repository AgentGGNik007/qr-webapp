# QR-Webapp

QR-Codes für Community-Events mit datensparsamer Scan-Statistik: Gescannt wird ein Shlink-Kurzlink,
die App prüft den Discord-Invite und leitet weiter.

- **Frontend:** React + Vite, **Backend:** Go, SQLite
- **Freistellung:** rembg (u2net) als eigener Container
- **Kurzlinks:** Shlink 5.1.9
- **Anmeldung:** Google-OAuth (Admins) und ein Bootstrap-Konto nur für Einladungen

Aufbau, Routen und Proxy-Anforderungen: [docs/architektur.md](docs/architektur.md).

## Ordner

| Ordner | Inhalt |
|--------|--------|
| `backend/` | Go-Dienst (API, Anmeldung, Zeitplan, Migrationen) |
| `frontend/` | React-App |
| `rembg/` | Python-Bilddienst |
| `deploy/` | `compose.yml`, `.env.example` |
| `migration/` | Übernahme der alten PHP-Daten |
| `docs/` | Architektur, Rechtstexte |
| `e2e/` | Ende-zu-Ende-Tests |

## Installation

Voraussetzungen: Docker mit Compose ab v2.24, ein Reverse-Proxy (Traefik) in einem externen
Docker-Netz, DNS für die drei Domains.

1. Images beschaffen: nach einem Release aus GHCR (`QR_VERSION=<version>`), oder aus einer
   exportierten Datei: `docker load -i qr-webapp-images.tar.gz`.
2. Verzeichnis anlegen und Konfiguration ausfüllen:
   ```sh
   sudo mkdir -p /opt/qr-stack/{data,qr-assets,shlink}
   sudo cp deploy/.env.example /opt/qr-stack/.env
   sudo chmod 600 /opt/qr-stack/.env
   ```
3. Passwort-Hash für das Bootstrap-Konto erzeugen und die ausgegebene Zeile übernehmen:
   ```sh
   docker run --rm -i ghcr.io/agentggnik007/qr-webapp:<version> hash-password
   ```
4. In der Google-Konsole einen OAuth-Client (Web) anlegen, Redirect-URI
   `https://admin.framenode.net/auth/google/callback`.
5. Starten:
   ```sh
   docker network create traefik   # falls noch nicht vorhanden
   docker compose --env-file /opt/qr-stack/.env -f deploy/compose.yml up -d
   ```
6. Daten übernehmen und den Kurzlink anlegen: siehe [migration/README.md](migration/README.md).
   Ohne alte Daten nur den Kurzlink:
   ```sh
   docker compose --env-file /opt/qr-stack/.env -f deploy/compose.yml run --rm app migrate
   ```
7. Anmelden (Erstanmeldung), sich selbst einladen, im Dashboard die Discord-Invite-URL speichern.

**Wichtig:** `SHLINK_BASE_URL` und `SHLINK_SLUG` ergeben den Inhalt der gedruckten QR-Codes.

Das Netz `proxy` braucht Internetzugang (Discord, Google, Mailserver).

## Entwicklung und Tests

```sh
cd backend  && go vet ./... && staticcheck ./... && go test ./...
cd frontend && npm ci && npm run lint && npm run build

docker build --build-arg APP_VERSION=dev --build-arg APP_BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ) \
  -t ghcr.io/agentggnik007/qr-webapp:dev .
docker build -t ghcr.io/agentggnik007/qr-webapp-rembg:dev rembg
(cd e2e && npm ci) && e2e/run.sh dev
```

Die E2E-Tests laufen im Image `mcr.microsoft.com/playwright:v1.56.1-noble` in einem Docker-Netz ohne
Internet: Die Produktionsdomains zeigen dort auf lokale Container, Google und Discord sind nachgebildet.

## Release

Ein Tag `v*` startet Tests und veröffentlicht `ghcr.io/agentggnik007/qr-webapp` und
`…/qr-webapp-rembg` (nur `linux/amd64`). Nach dem ersten Mal prüfen, dass beide Pakete öffentlich sind.

```sh
git tag v1.0.0 && git push origin v1.0.0
```

## Verantwortlicher

**Niklas Rühl** – [datenschutz@framenode.net](mailto:datenschutz@framenode.net)
