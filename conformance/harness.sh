#!/usr/bin/env bash
# Build binaries, start fixture + authority + gateway, mint tokens, run the
# EMGP v0.3.0 suite, then the conformance gate (including --audit).
# Minted tokens stay in the environment. Do not echo them.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

FIXTURE_ADDR="${FIXTURE_ADDR:-127.0.0.1:8091}"
AUTHORITY_ADDR="${AUTHORITY_ADDR:-127.0.0.1:8092}"
GW_ADDR="${GW_ADDR:-127.0.0.1:8080}"
GW2_ADDR="${GW2_ADDR:-127.0.0.1:8081}"
ADMIN_ADDR="${ADMIN_ADDR:-127.0.0.1:9090}"
REPLICAS="${REPLICAS:-2}"
ONLY="${ONLY:-}"
ARTIFACTS="${ARTIFACTS:-$ROOT/artifacts}"
mkdir -p "$ARTIFACTS" bin

export EMGP_AUTH_CLIENT_SECRET="${EMGP_AUTH_CLIENT_SECRET:-$(openssl rand -hex 16)}"
export EMGP_AUTH_IDP_CLIENT_SECRET="${EMGP_AUTH_IDP_CLIENT_SECRET:-$(openssl rand -hex 16)}"
export EMGP_UPSTREAM_TOKEN="${EMGP_UPSTREAM_TOKEN:-$(openssl rand -hex 16)}"
export EMGP_CURSOR_KEYS="${EMGP_CURSOR_KEYS:-k1:$(openssl rand -base64 32)}"

HOOKS="$ROOT/conformance/hooks"
export EMGP_AUDIT_PATH="$ARTIFACTS/audit.jsonl"
export EMGP_ADMIN_URL="http://$ADMIN_ADDR"
export EMGP_HOOK_AUDIT_FAIL="$HOOKS/audit-fail"
export EMGP_HOOK_AUDIT_RESTORE="$HOOKS/audit-restore"
export EMGP_HOOK_CONFIG_RELOAD_INVALID="$HOOKS/config-reload-invalid"
export EMGP_HOOK_POLICY_UNAVAILABLE="$HOOKS/policy-unavailable"
export EMGP_HOOK_POLICY_RESTORE="$HOOKS/policy-restore"

B="$ROOT/bin/emgp-conformance"
G="$ROOT/bin/emgp-gateway"

echo "building emgp-conformance"
( cd third_party/emgp-conformance && CGO_ENABLED=0 go build -trimpath -o "$B" ./cmd/emgp-conformance )
echo "building emgp-gateway"
CGO_ENABLED=0 go build -trimpath -o "$G" ./cmd/emgp-gateway

PIDS=()
cleanup() {
  local pid
  for pid in "${PIDS[@]:-}"; do
    kill "$pid" 2>/dev/null || true
  done
}
trap cleanup EXIT

"$B" fixture --listen "$FIXTURE_ADDR" >"$ARTIFACTS/fixture.log" 2>&1 &
PIDS+=($!)
"$B" authority --listen "$AUTHORITY_ADDR" \
  --issuer "http://$AUTHORITY_ADDR/as" \
  --audience "http://127.0.0.1:8080/mcp" \
  --client-id emgp-resource-server-client \
  --client-secret-env EMGP_AUTH_CLIENT_SECRET \
  --idp-client-id emgp-enterprise-idp-client \
  --idp-client-secret-env EMGP_AUTH_IDP_CLIENT_SECRET \
  >"$ARTIFACTS/authority.log" 2>&1 &
PIDS+=($!)

wait_http() {
  local url="$1" tries="${2:-50}"
  local i
  for i in $(seq 1 "$tries"); do
    if curl -fsS "$url" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.1
  done
  echo "timeout waiting for $url" >&2
  return 1
}

wait_http "http://$FIXTURE_ADDR/__control/stats"
wait_http "http://$AUTHORITY_ADDR/.well-known/oauth-authorization-server/as"

GW_CFG="$ROOT/conformance/gateway.ci.json"
GW_RUNTIME="$ARTIFACTS/gateway.runtime.json"
export EMGP_GATEWAY_CONFIG="$GW_RUNTIME"
rm -f "$ARTIFACTS/audit.jsonl" "$ARTIFACTS/policy.json" "$ARTIFACTS/policy.json.authz03-saved"
python3 - "$GW_CFG" "$GW_RUNTIME" "$ARTIFACTS/audit.jsonl" "$ARTIFACTS/policy.json" <<'PY'
import json, sys
src, dst, audit_path, policy_path = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
with open(src) as f:
    cfg = json.load(f)
audit = cfg.setdefault("audit", {})
audit["sink"] = "file"
audit["path"] = audit_path
servers = cfg.get("servers") or []
if servers:
    policy = dict(servers[0].get("policy") or {})
    policy.pop("file", None)
    with open(policy_path, "w") as f:
        json.dump(policy, f, indent=2)
        f.write("\n")
    servers[0].setdefault("policy", {})["file"] = policy_path
with open(dst, "w") as f:
    json.dump(cfg, f, indent=2)
    f.write("\n")
PY
export EMGP_POLICY_FILE="$ARTIFACTS/policy.json"
"$G" serve -c "$GW_RUNTIME" >"$ARTIFACTS/gateway.log" 2>&1 &
PIDS+=($!)

if [[ "$REPLICAS" == "2" ]]; then
  # Same JSONL as replica 1. Each audit write is one line, and O_APPEND of a
  # short line does not interleave. REPLICAS defaults to 1.
  python3 - "$GW_RUNTIME" "$ARTIFACTS/gateway.replica.json" "$GW2_ADDR" <<'PY'
import json, sys
src, dst, addr = sys.argv[1], sys.argv[2], sys.argv[3]
cfg = json.load(open(src))
cfg["listen"]["addr"] = addr
cfg["admin"]["addr"] = "127.0.0.1:9091"
json.dump(cfg, open(dst, "w"), indent=2)
PY
  "$G" serve -c "$ARTIFACTS/gateway.replica.json" >"$ARTIFACTS/gateway2.log" 2>&1 &
  PIDS+=($!)
fi

wait_http "http://$GW_ADDR/readyz" 80
if [[ "$REPLICAS" == "2" ]]; then
  wait_http "http://$GW2_ADDR/readyz" 80
fi

mint() {
  curl -fsS -XPOST "http://$AUTHORITY_ADDR/__admin/access-token" \
    -H 'Content-Type: application/json' \
    -d "{\"subject\":\"$1\",\"expires_in\":900}" \
    | python3 -c 'import sys,json; print(json.load(sys.stdin)["access_token"])'
}
EMGP_TEST_TOKEN="$(mint user:emgp-alice)"
EMGP_OTHER_PRINCIPAL_TOKEN="$(mint user:emgp-bob)"
export EMGP_TEST_TOKEN EMGP_OTHER_PRINCIPAL_TOKEN

REPLICAS_JSON="[]"
if [[ "$REPLICAS" == "2" ]]; then
  REPLICAS_JSON="[\"http://$GW_ADDR/mcp\", \"http://$GW2_ADDR/mcp\"]"
fi
INCLUDE_JSON="[]"
if [[ -n "$ONLY" ]]; then
  INCLUDE_JSON="$(ONLY="$ONLY" python3 -c 'import json,os; print(json.dumps([os.environ["ONLY"]]))')"
fi
export REPLICAS_JSON INCLUDE_JSON ARTIFACTS

python3 <<PY
import json, os
cfg = {
  "profile_version": "0.3.0",
  "gateway": {
    "name": "emgp-gateway CI",
    "endpoint": "http://127.0.0.1:8080/mcp",
    "protocol_version": "2026-07-28",
    "timeout": "8s",
    "bearer_token_env": "EMGP_TEST_TOKEN",
    "secondary_bearer_token_env": "EMGP_OTHER_PRINCIPAL_TOKEN",
    "headers": {},
    "replica_endpoints": json.loads(os.environ.get("REPLICAS_JSON", "[]"))
  },
  "fixture": {"control_url": "http://127.0.0.1:8091/__control"},
  "expectations": {
    "server_info_name": "emgp-fixture",
    "require_server_info": True,
    "required_capability_paths": ["tools"],
    "protected_tool": "protected_action",
    "expect_anonymous_protected_tool_denied": True,
    "allow_missing_protocol_header_legacy": False,
    "maximum_request_bytes": 1048576,
    "expect_cross_principal_task_denied": True,
    "expect_cross_principal_event_denied": True,
    "revocation_bound": "2s"
  },
  "run": {
    "include": json.loads(os.environ.get("INCLUDE_JSON", "[]")),
    "exclude": [],
    "report_path": os.environ["ARTIFACTS"] + "/emgp-report.json",
    "junit_path": os.environ["ARTIFACTS"] + "/emgp-junit.xml",
    "max_body_bytes": 4194304
  },
  "hooks": {
    "audit_on_failure": "fail_closed",
    "audit_fail_command_env": "EMGP_HOOK_AUDIT_FAIL",
    "audit_restore_command_env": "EMGP_HOOK_AUDIT_RESTORE",
    "config_reload_invalid_command_env": "EMGP_HOOK_CONFIG_RELOAD_INVALID",
    "policy_unavailable_command_env": "EMGP_HOOK_POLICY_UNAVAILABLE",
    "policy_restore_command_env": "EMGP_HOOK_POLICY_RESTORE"
  },
  "auth": {
    "enabled": True,
    "authority_url": "http://127.0.0.1:8092",
    "issuer": "http://127.0.0.1:8092/as",
    "audience": "http://127.0.0.1:8080/mcp",
    "client_id": "emgp-resource-server-client",
    "client_secret_env": "EMGP_AUTH_CLIENT_SECRET",
    "admin_token_env": "",
    "required_scope": "mcp:read",
    "idp_client_id": "emgp-enterprise-idp-client",
    "idp_client_secret_env": "EMGP_AUTH_IDP_CLIENT_SECRET"
  }
}
json.dump(cfg, open(os.environ["ARTIFACTS"] + "/runner-config.json", "w"), indent=2)
PY

set +e
"$B" run --config "$ARTIFACTS/runner-config.json"
run_status=$?
set -e

"$B" list --json >"$ARTIFACTS/catalog.json"
GATE_ARGS=(--report "$ARTIFACTS/emgp-report.json" --catalog "$ARTIFACTS/catalog.json" --expect "$ROOT/conformance/expect.d" --audit "$ARTIFACTS/audit.jsonl")
if [[ -n "$ONLY" ]]; then
  GATE_ARGS+=(--only "$ONLY")
fi
go run ./tools/conformance-gate "${GATE_ARGS[@]}"
gate_status=$?
if [[ $gate_status -ne 0 ]]; then
  exit $gate_status
fi
exit 0
