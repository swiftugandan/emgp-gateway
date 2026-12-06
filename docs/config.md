# Configuration

`emgp-gateway validate -c FILE` loads FILE with unknown fields rejected and prints every problem with its JSON path and a hint.

Secrets are references only: `*_env` or `*_file`. An inline `"value": "…"` fails validation.

A SHA-256 digest of the canonical config (secret references excluded) goes into logs, audit events and `emgp-gateway status`.

<!-- owner: F0 -->

## Example

```json
{
  "version": 1,
  "listen": { "addr": "127.0.0.1:8080" },
  "admin":  { "addr": "127.0.0.1:9090", "token_env": "", "tls_cert_file": "", "tls_key_file": "" },
  "protocol": { "supported_versions": ["2026-07-28"], "allow_legacy_clients": false },
  "limits": { "max_request_bytes": 1048576, "max_response_bytes": 8388608, "upstream_timeout": "30s", "shutdown_grace": "20s" },
  "auth": {
    "mode": "jwt",
    "authorization_servers": [ { "issuer": "http://127.0.0.1:8092/as", "jwks_uri": "http://127.0.0.1:8092/as/jwks.json" } ],
    "accepted_algs": ["RS256", "ES256"], "require_typ": "at+jwt", "clock_skew": "60s", "jwks_min_refresh": "30s"
  },
  "servers": [ {
    "id": "fixture",
    "path": "/mcp",
    "resource": "http://127.0.0.1:8080/mcp",
    "scopes_supported": ["mcp:read", "mcp:write"],
    "upstream": { "url": "http://127.0.0.1:8091/mcp",
                  "credential": { "type": "static", "header": "Authorization", "value_env": "EMGP_UPSTREAM_TOKEN", "prefix": "Bearer " } },
    "policy": { "default_scopes": ["mcp:read"], "tools": { "protected_action": { "scopes": ["mcp:read"] } } },
    "extensions": { "tasks": {"enabled": true}, "skills": {"enabled": true}, "ui": {"enabled": true}, "events": {"enabled": true, "delivery": ["poll"]} }
  } ],
  "state":  { "tasks": { "store": "memory", "max_ttl": "24h" }, "events": { "cursor_keys_env": "EMGP_CURSOR_KEYS", "cursor_ttl": "24h" } },
  "audit":  { "sink": "stdout", "path": "", "on_failure": "fail_closed", "redact_subject": false },
  "telemetry": { "metrics": true, "tracing": "w3c" },
  "log":    { "level": "info", "format": "json" }
}
```

`resource` is the canonical URI clients put in `aud`. It is not the listen address. Replica 2 may listen on `:8081` while `resource` stays `http://127.0.0.1:8080/mcp`. `http` is allowed only for loopback hosts.

F0 CI uses `credential.type: "none"` so the fixture is reached without a minted upstream token. Workstream B switches CI to `static` so AUTHN-01 can check credential injection.

## Reload

The live snapshot is an `atomic.Pointer`. SIGHUP loads, validates fully, then swaps. A bad file keeps the last known good config.

Workstreams add validation only in `internal/config/validate_<area>.go`. Changing a field on a config struct needs a `contract-change` pull request.

<!-- owner: A -->

Protocol fields: `protocol.supported_versions`, `protocol.allow_legacy_clients`. Default `allow_legacy_clients` is false.

<!-- owner: B -->

Auth fields: `auth.mode`, `authorization_servers`, `accepted_algs`, `require_typ`, `clock_skew`, `jwks_min_refresh`, `revocation` (reserved). Credential types: `none`, `static`, `oauth_client_credentials`.

<!-- owner: C -->

## State and extensions

`state.tasks.store` is `memory` in M1. A shared store for multi-replica deployments is post-M1 (`P-1`). `state.tasks.max_ttl` caps how long a recorded task owner is kept. The recorder uses `min(ttlMs, max_ttl)` from a `resultType=task` response.

`state.events.cursor_keys_env` names the environment variable that holds the HMAC key ring (`kid:base64(32 bytes),…`). The first key is active for sealing. Every key in the ring can verify. Default name is `EMGP_CURSOR_KEYS`. F0's `wire.go` calls `events.ParseKeyRing("")`, so the sealer reads `EMGP_CURSOR_KEYS` when the spec is empty. `state.events.cursor_ttl` is the sealed-cursor lifetime.

`servers[].extensions.tasks`, `skills`, `ui` are `{ "enabled": true|false }`. `servers[].extensions.events` is `{ "enabled": true, "delivery": ["poll"] }`. M1 accepts `poll` only.

<!-- owner: D -->

`audit`, `telemetry`, `log`, admin listener token and TLS.
