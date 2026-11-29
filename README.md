# HomeLab-Dashboard — Admin Panel & Auth/Control Sidecar (`admin-panel` branch)

Dedicated branch containing the authenticated **Admin Dashboard** (`homepage-admin`), Go auth & telemetry/control sidecar (`casavault-control`), and injected Web UI assets.

## Contents
- `main.go`, `auth.go`, `appearance.go`, `public_catalog.go`, `apps_actions.go`, `docker_actions.go`, `telemetry.go` (+ `*_test.go`): Go sidecar & auth proxy (`:3006` → `127.0.0.1:3007`).
- `web/`: Authenticated login UI (`login.html`) and Admin Panel CSS/JS overlays (`admin-inject.css`, `admin-inject.js`).
- `stack/admin/`: Sanitized & anonymized Homepage Admin YAML & custom assets (`services.yaml`, `settings.yaml`, `widgets.yaml`, `docker.yaml`, `bookmarks.yaml`, `custom.css`, `custom.js`).
- `stack/docker-compose.admin.yml`, `stack/admin.env.example`, `config.env.example`: Sanitized configuration templates (no secrets committed).
- `casavault-control.service` & `deploy.sh`: Systemd unit & deployment script.

## Verify & Run
```bash
cp config.env.example config.env
cp stack/admin.env.example stack/admin.env
go test ./...
docker compose -f stack/docker-compose.admin.yml up -d
```
