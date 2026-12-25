#!/usr/bin/env bash
# Boots Proxmox VE in a privileged container that only this machine can reach, applies the
# documented setups and runs the tests against it.
set -euo pipefail
cd "$(dirname "$0")/../.."
export MSYS_NO_PATHCONV=1 # Git Bash on Windows would rewrite the paths

name=proxmox-mcp-e2e
trap 'docker rm -f "$name" >/dev/null 2>&1' EXIT
docker build -q -t "$name" test/e2e
docker run -d --name "$name" --hostname pve1 --privileged --cgroupns=host --tmpfs /run --tmpfs /tmp \
  -p 127.0.0.1:18007:8006 "$name" >/dev/null

echo "Waiting for the Proxmox API..."
for i in $(seq 60); do
  docker exec "$name" sh -c "test -s /etc/pve/pve-root-ca.pem && pvesh get /nodes/pve1/status && curl -fsSk https://127.0.0.1:8006/" >/dev/null 2>&1 && break
  if [ "$i" = 60 ]; then
    docker exec "$name" systemctl --failed --no-pager || true
    docker exec "$name" journalctl --no-pager -n 50 || true
    exit 1
  fi
  sleep 2
done

docker exec "$name" sh -c 'cat /etc/pve/pve-root-ca.pem' > test/e2e/ca.pem
docker cp -q test/e2e/setup.sh "$name:/root/setup.sh"
E2E_TOKENS=$(docker exec "$name" sh /root/setup.sh)
export E2E_TOKENS
E2E_URL=https://127.0.0.1:18007 go test -tags e2e -count=1 -v ./test/e2e/
