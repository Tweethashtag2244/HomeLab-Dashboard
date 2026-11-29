# HomeLab-Dashboard

Custom split **Public (`:3005`)** and authenticated **Admin + Control Sidecar (`:3006` → `:3007`)** dashboard stack built on [gethomepage/homepage](https://github.com/gethomepage/homepage) and a lightweight Go sidecar (`casavault-control`).

> **Zero Secrets Included:** All runtime `.env` / `admin.env` / `config.env` / `auth.json` / `initial-password.txt` files and API credentials are excluded via `.gitignore`. Only sanitized `.example` templates are committed.

---

## Repository Branches

| Branch | Contents | Purpose |
| --- | --- | --- |
| **`main`** | Full unified repository (Go auth/control sidecar, Web UI overlays, Docker Compose stack for both Admin & Public panels, deployment script, systemd unit) | Complete reference & single-command deployment |
| **`admin-panel`** | Admin Panel YAML/CSS/JS, Go Auth & Control sidecar, `web/` UI overlays, `docker-compose.admin.yml`, `config.env.example`, `deploy.sh`, `casavault-control.service` | Standalone Admin Dashboard + Auth/Controls |
| **`public-panel`** | Sanitized Public Panel files (`public/services.yaml`, `public/settings.yaml`, `public/widgets.yaml`, `public/bookmarks.yaml`, `public/custom.css`, `public/custom.js`), `urls.json`, `docker-compose.public.yml` | Standalone Public Landing Dashboard |

---

## Key Features

- **Dual-Instance Split Security Architecture:**
  - `homepage-public` (`:3005`): Zero API keys, zero Docker socket mount, lightweight public catalog & HTTP reachability dots.
  - `homepage-admin` (`127.0.0.1:3007`, fronted by `casavault-control` on `:3006`): Protected behind Bcrypt/HMAC session authentication (`auth.go`), TOTP/password management, CSRF protection, and fail2ban-friendly auth throttling.
- **Location-Aware URL Switching (`stack/urls.json`):**
  - Accessing via LAN IP (`192.168.1.100`) opens local HTTP/LAN service URLs automatically for maximum throughput and minimal latency; accessing via external domain (`*.homelab.example.com`) automatically resolves reverse-proxied HTTPS links.
- **Unified Frosted-Glass & Adaptive Appearance System (`appearance.go` + `web/admin-inject.{css,js}` + `stack/public/custom.{css,js}`):**
  - Independent appearance presets for Admin Light/Dark and Public Light/Dark modes (solid colors, gradients, static/live wallpapers, frosted glass blur, dynamic contrast theming, orientation options for Specs/Stats panel, right-click "Add to Public Dashboard" presets).
- **Deep Admin Controls (`docker_actions.go`, `telemetry.go`, `apps_actions.go`):**
  - Passive `/proc/diskstats` standby-safe DAS HDD monitoring (zero `smartctl` wakeups on `RTL9201DP` USB bridges), NVMe temperature/SMART telemetry, CPU/RAM/RAPL power draw, Tailscale & Gluetun VPN status.
  - Docker lifecycle controls (start/stop/restart/on-demand apps, `fstrim`), Jellyseerr request editing (root folder, quality profile, 4K) + approval, qBittorrent torrent queue/priority management, and Jellyfin Scheduled Tasks triggering.

---

## Quick Setup (Sanitized Templates)

1. Copy env templates and fill in your own secrets (**never commit real env files**):
   ```bash
   cp config.env.example config.env          # Deployed to /etc/casavault-home/config.env (chmod 600)
   cp stack/admin.env.example stack/admin.env # Loaded by homepage-admin container (chmod 600)
   ```
2. Update hosts/IPs in `stack/docker-compose.yml` (`HOMEPAGE_ALLOWED_HOSTS`), `stack/urls.json`, and `stack/admin/*.yaml` / `stack/public/*.yaml` for your LAN/domain.
3. Build & verify Go sidecar tests:
   ```bash
   go test ./...
   ```
4. Deploy with `./deploy.sh` or `docker compose -f stack/docker-compose.yml up -d`.

---

## Pushing to GitHub

Run `./push-to-github.sh` after installing and authenticating the GitHub CLI (`gh auth login`), or push manually to your `HomeLab-Dashboard` remote:

```bash
git remote add origin git@github.com:<YOUR_USER>/HomeLab-Dashboard.git
git push -u origin main admin-panel public-panel
```
