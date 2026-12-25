#!/usr/bin/env bash
# Installs the chart in a throwaway kind cluster, in a namespace that enforces the
# restricted Pod Security Standard, and talks to the server through its Service.
set -euo pipefail
cd "$(dirname "$0")/.."

cluster=proxmox-mcp-test
work=$(mktemp -d)
export KUBECONFIG=$work/kubeconfig # leave the user's own alone
token=$(head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n')
kind() { go tool -modfile=tools/go.mod kind "$@"; }
k() { kubectl -n mcp "$@"; }

trap 'kind delete cluster --name "$cluster" >/dev/null 2>&1; rm -rf "$work"' EXIT
docker build -q -t proxmox-mcp-server:test .
kind create cluster --name "$cluster" --wait 120s
kind load docker-image proxmox-mcp-server:test --name "$cluster"

kubectl create namespace mcp
kubectl label namespace mcp pod-security.kubernetes.io/enforce=restricted
k create secret generic proxmox --from-literal=tokenID='mcp@pve!mcp' --from-literal=tokenSecret=not-a-real-secret
k create secret generic access --from-literal=token="$token"
helm install mcp charts/proxmox-mcp-server -n mcp --wait --timeout 120s \
  --set image.repository=proxmox-mcp-server --set image.tag=test --set image.pullPolicy=Never \
  --set proxmox.url=https://pve.example.com:8006 --set proxmox.existingSecret=proxmox --set auth.existingSecret=access

k port-forward svc/mcp-proxmox-mcp-server 18000:8000 >/dev/null &
forward=$!
trap 'kill "$forward" 2>/dev/null; kind delete cluster --name "$cluster" >/dev/null 2>&1; rm -rf "$work"' EXIT
for _ in $(seq 20); do curl -fsS -o /dev/null http://127.0.0.1:18000/healthz 2>/dev/null && break; sleep 0.5; done

ask() {
  curl -sS -o "$work/answer" -w '%{http_code}' http://127.0.0.1:18000/mcp -H 'Content-Type: application/json' \
    -H 'Accept: application/json, text/event-stream' "$@" -d '{"jsonrpc":"2.0","id":1,"method":"tools/list"}'
}
[ "$(ask)" = 401 ] || { echo "a request without a token was not refused"; exit 1; }
[ "$(ask -H "Authorization: Bearer $token")" = 200 ] || { echo "a request with the token failed"; cat "$work/answer"; exit 1; }
grep -q '"list_guests"' "$work/answer"
if grep -q '"api_write"' "$work/answer"; then echo "the default mode offers changes"; exit 1; fi
echo "The chart works: restricted pod, token required, read-only by default."
