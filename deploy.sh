#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
SOCK="${HOME}/.ssh/cm-casavault"
HOST="root@192.168.1.100"
HP="/srv/dev-disk-by-uuid-11111111-1111-4111-8111-111111111111/proxshare-ssd/StackData/AppData/homepage"

scp -o "ControlPath=${SOCK}" dist/casavault-control "${HOST}:/usr/local/bin/casavault-control.new"
scp -o "ControlPath=${SOCK}" stack/admin/custom.css stack/admin/custom.js "${HOST}:${HP}/admin/"
scp -o "ControlPath=${SOCK}" stack/public/custom.css stack/public/custom.js "${HOST}:${HP}/public/"

ssh -S "${SOCK}" "${HOST}" "
set -e
mv /usr/local/bin/casavault-control.new /usr/local/bin/casavault-control
chmod 755 /usr/local/bin/casavault-control
chown -R 1000:100 '${HP}/admin' '${HP}/public'
systemctl restart casavault-control.service
sleep 1
systemctl is-active casavault-control.service
docker ps --filter name=homepage --format '{{.Names}} | {{.Status}}'
"
