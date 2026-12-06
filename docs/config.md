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

`state.tasks`, `state.events.cursor_keys_env`, `servers[].extensions`.

<!-- owner: D -->

`audit`, `telemetry`, `log`, admin listener token and TLS.

`telemetry.metrics` is a bool, default false. When true, admin `/metrics` serves a Prometheus text registry (stdlib, no client library). These families are present at zero before any traffic:

- `emgp_requests_total{route,method,outcome,reason}`
- `emgp_request_duration_seconds` (histogram, labels `route` and `method`)
- `emgp_upstream_duration_seconds{route}`
- `emgp_jwks_refresh_total{issuer,result}`
- `emgp_audit_write_failures_total`

When false, observations are dropped and `/metrics` stays empty.

`telemetry.tracing` defaults to `w3c`. That mode forwards a valid inbound `traceparent` (`00-{32 hex}-{16 hex}-{flags}`) unchanged and generates one in that form when the header is missing or invalid. Any other value disables propagation.
