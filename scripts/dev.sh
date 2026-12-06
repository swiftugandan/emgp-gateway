#!/usr/bin/env bash
# Start fixture, authority and gateway on loopback for local development.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
mkdir -p bin artifacts
export EMGP_AUTH_CLIENT_SECRET="${EMGP_AUTH_CLIENT_SECRET:-$(openssl rand -hex 16)}"
export EMGP_AUTH_IDP_CLIENT_SECRET="${EMGP_AUTH_IDP_CLIENT_SECRET:-$(openssl rand -hex 16)}"
export EMGP_UPSTREAM_TOKEN="${EMGP_UPSTREAM_TOKEN:-$(openssl rand -hex 16)}"
export EMGP_CURSOR_KEYS="${EMGP_CURSOR_KEYS:-k1:$(openssl rand -base64 32)}"

B="$ROOT/bin/emgp-conformance"
G="$ROOT/bin/emgp-gateway"
[[ -x "$B" ]] || ( cd third_party/emgp-conformance && CGO_ENABLED=0 go build -trimpath -o "$B" ./cmd/emgp-conformance )
[[ -x "$G" ]] || CGO_ENABLED=0 go build -trimpath -o "$G" ./cmd/emgp-gateway

PIDS=()
cleanup() { for p in "${PIDS[@]:-}"; do kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT

"$B" fixture --listen 127.0.0.1:8091 >artifacts/dev-fixture.log 2>&1 &
PIDS+=($!)
"$B" authority --listen 127.0.0.1:8092 \
  --issuer http://127.0.0.1:8092/as --audience http://127.0.0.1:8080/mcp \
  --client-id emgp-resource-server-client --client-secret-env EMGP_AUTH_CLIENT_SECRET \
  --idp-client-id emgp-enterprise-idp-client --idp-client-secret-env EMGP_AUTH_IDP_CLIENT_SECRET \
  >artifacts/dev-authority.log 2>&1 &
PIDS+=($!)
sleep 0.4
"$G" serve -c conformance/gateway.ci.json >artifacts/dev-gateway.log 2>&1 &
PIDS+=($!)

echo "fixture   http://127.0.0.1:8091/mcp"
echo "authority http://127.0.0.1:8092/as"
echo "gateway   http://127.0.0.1:8080/mcp"
echo "admin     http://127.0.0.1:9090/admin/v1/status"
echo "readyz    http://127.0.0.1:8080/readyz"
echo "Ctrl-C stops all three."
wait
