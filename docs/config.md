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

## Protocol

`protocol.supported_versions` is the list copied into `data.supported` on `unsupported_protocol_version`. Each entry must be an MCP protocol date `YYYY-MM-DD`. Include `2026-07-28` for the current suite baseline.

`protocol.allow_legacy_clients` defaults to false. When it is false, a missing `MCP-Protocol-Version` header is `header_missing` (`-32020`). When it is true, clients may omit that header. A present unsupported header is still rejected.

`servers[].resource` is the audience URI. It is not `listen.addr`. A second replica may listen on `127.0.0.1:8081` while `resource` stays `http://127.0.0.1:8080/mcp`. The harness default is `REPLICAS=2`.

`servers[].extensions` controls what `server/discover` may advertise. Disabled Tasks, Skills, UI or Events keys are stripped. Events delivery other than `poll` is removed. `cacheScope` is never changed from `private` to `public`.

<!-- owner: B -->

## Auth

- `auth.mode`: `jwt` (default) or `none`. `none` leaves callers anonymous.
- `auth.authorization_servers`: trusted issuers and their `jwks_uri`. JWKS is fetched from these URLs only (no redirects, 1 MiB cap, TLS except loopback). The IdP issuer (`…/idp`) is not listed and is not trusted for resource tokens.
- `auth.accepted_algs`: `RS256` and `ES256` only. `none` and HMAC algorithms are rejected.
- `auth.require_typ`: `at+jwt`. A raw ID-JAG (`oauth-id-jag+jwt`) is `invalid_token`.
- `auth.clock_skew`: applied to `exp`, `nbf` and `iat`. Default `60s`.
- `auth.jwks_min_refresh`: an unknown `kid` triggers one fetch after this interval, then rejection. Other keys are never tried. Default `30s`.
- `auth.revocation` is reserved (AUTHZ-06) and unused in M1.

`servers[].resource` is the canonical audience and the RFC 9728 `resource` value. It is not the listen address.

RFC 9728 metadata is served at `GET /.well-known/oauth-protected-resource{servers[].path}` with `authorization_servers` from the trusted issuers, `scopes_supported` from the route, and `bearer_methods_supported: ["header"]`.

Missing bearer → 401 `missing_token` with `WWW-Authenticate: Bearer resource_metadata="…"`. Failed JWT validation → 401 `invalid_token`. Lacking scope → 403 `insufficient_scope` (workstream B authorizer).

Upstream credential types: `none`, `static`, `oauth_client_credentials`. CI uses `static` with runtime `EMGP_UPSTREAM_TOKEN` so AUTHN-01 can prove the inbound bearer is not forwarded. `static` and `oauth_client_credentials` are implemented in #24.

<!-- owner: C -->

## State and extensions

`state.tasks.store` is `memory` in M1. A shared store for multi-replica deployments is post-M1 (`P-1`). `state.tasks.max_ttl` caps how long a recorded task owner is kept. The recorder uses `min(ttlMs, max_ttl)` from a `resultType=task` response.

`state.events.cursor_keys_env` names the environment variable that holds the HMAC key ring (`kid:base64(32 bytes),…`). The first key is active for sealing. Every key in the ring can verify. Default name is `EMGP_CURSOR_KEYS`. F0's `wire.go` calls `events.ParseKeyRing("")`, so the sealer reads `EMGP_CURSOR_KEYS` when the spec is empty. `state.events.cursor_ttl` is the sealed-cursor lifetime.

`servers[].extensions.tasks`, `skills`, `ui` are `{ "enabled": true|false }`. `servers[].extensions.events` is `{ "enabled": true, "delivery": ["poll"] }`. M1 accepts `poll` only.

<!-- owner: D -->

`audit`, `telemetry`, `log`, admin listener token and TLS.
