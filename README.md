# HomeLab-Dashboard — Public Panel (`public-panel` branch)

Dedicated branch containing the lightweight, zero-secret **Public Landing Dashboard** (`homepage-public` on `:3005`).

## Contents
- `public/services.yaml`, `public/settings.yaml`, `public/widgets.yaml`, `public/bookmarks.yaml`: Anonymized Public service catalog & HTTP `siteMonitor` status checks (zero API keys, zero Docker socket).
- `public/custom.css` & `public/custom.js`: Adaptive frosted-glass theming, wallpaper modes, collapsible sections, and LAN vs. reverse-proxy domain URL resolution (`__cvPublicUrls`).
- `urls.json`: Clean LAN/External URL mapping reference.
- `docker-compose.public.yml`: Standalone container definition for `homepage-public`.

## Run
```bash
docker compose -f docker-compose.public.yml up -d
```
