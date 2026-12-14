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
- `auth.revocation.introspection_url`: RFC 7662 endpoint consulted after JWT validation. Empty disables introspection. HTTP is allowed only for loopback; redirects are not followed; the response is capped at 64 KiB.
- `auth.revocation.bound`: declared revocation-latency bound. A positive introspection result is cached for at most this duration, so a revoke is denied within the bound. `0s` means every request is introspected. Inactive results are cached for 5 minutes (or the bound, whichever is longer). Introspection errors are not cached and fail closed.
- `auth.revocation.client_id`, `client_secret_env`, `client_secret_file`: `client_secret_basic` credentials for the introspection endpoint. Required when `introspection_url` is set. Secrets are references only.

When introspection is configured, a revoked or inactive token is HTTP 401 `invalid_token` and never reaches upstream. Introspection errors fail closed (same 401). These `client_*` fields are new on the existing `Revocation` struct (contract change).

`servers[].resource` is the canonical audience and the RFC 9728 `resource` value. It is not the listen address.

RFC 9728 metadata is served at `GET /.well-known/oauth-protected-resource{servers[].path}` with `authorization_servers` from the trusted issuers, `scopes_supported` from the route, and `bearer_methods_supported: ["header"]`.

Missing bearer → 401 `missing_token` with `WWW-Authenticate: Bearer resource_metadata="…"`. Failed JWT validation → 401 `invalid_token`. Lacking scope → 403 `insufficient_scope` (workstream B authorizer). When `servers[].policy.file` is set and that file cannot be read or parsed, the authorizer answers 503 `policy_unavailable` and does not contact upstream.

`servers[].policy.file` is an optional absolute path to a JSON policy document with the same shape as the inline `policy` object (`default_scopes`, `tools`, `prompts`, `resources`, `methods`). When it is set, the authorizer re-reads that file on every decision and uses it instead of the inline fields. A missing, unreadable, oversized (over 1 MiB) or invalid document is fail-closed: the request is denied before upstream. Validate uses the same 1 MiB cap. An empty `file` keeps the previous in-config policy and has no unavailability path. The file is checked at `validate` / startup; after start, unavailability is visible on the next request without a reload.

Upstream credential types: `none`, `static`, `oauth_client_credentials`. CI uses `static` with runtime `EMGP_UPSTREAM_TOKEN` so AUTHN-01 can prove the inbound bearer is not forwarded. `static` and `oauth_client_credentials` are implemented in #24.

<!-- owner: C -->

## State and extensions

`state.tasks.store` is `memory` in M1. A shared store for multi-replica deployments is post-M1 (`P-1`). `state.tasks.max_ttl` caps how long a recorded task owner is kept. The recorder uses `min(ttlMs, max_ttl)` from a `resultType=task` response.

`state.events.cursor_keys_env` names the environment variable that holds the HMAC key ring (`kid:base64(32 bytes),…`). The first key is active for sealing. Every key in the ring can verify. Default name is `EMGP_CURSOR_KEYS`. F0's `wire.go` calls `events.ParseKeyRing("")`, so the sealer reads `EMGP_CURSOR_KEYS` when the spec is empty. `state.events.cursor_ttl` is the sealed-cursor lifetime.

`servers[].extensions.tasks`, `skills`, `ui` are `{ "enabled": true|false }`. `servers[].extensions.events` is `{ "enabled": true, "delivery": ["poll"] }`. M1 accepts `poll` only.

<!-- owner: D -->

`audit.sink` is `stdout` (default) or `file`.

`audit.path` is the JSONL file appended when `sink` is `file`. The process creates the file if it is missing. The path is required for `file`.

`audit.on_failure` is `fail_closed` (default) or `fail_open`. `fail_closed` answers HTTP 503 `audit_unavailable` and does not return the original result when the sink write fails. `fail_open` logs the write error and the request continues.

`audit.redact_subject` clears `subject` before the event is written. Events never contain tokens, headers, bodies, arguments or cursors. A JWT-shaped string in any audit field is removed. `name` is limited to 256 bytes and `rpc_id` to 128.

Every sink also keeps a ring of the last 1024 sanitized events. `Reader.Recent` filters that ring by outcome, reason and route. `GET /admin/v1/audit` reads this ring. `limit` defaults to 100 and is capped at 1000. `outcome`, `reason`, and `route` are the same filters. A bad query is HTTP 400 JSON.

`admin.conformance_report_path` is the filesystem path of the last EMGP suite JSON report. `GET /admin/v1/conformance` returns that file. An empty path or a missing file is HTTP 404 with a short JSON hint. The response does not include the path. JWT-shaped strings, bearer tokens, and values of secret-named fields are removed before the bytes are written. The suite report is written without tokens; the scrub still runs.

`GET /admin/v1/status` lists each route's enabled extensions and `auth.issuers` from `auth.authorization_servers`. `jwks_fetched_at` and `key_ids` stay empty until JWKS is fetched.

`emgp-gateway status -c FILE` prints a table of those values. Colour is for a TTY only; `--json` is never coloured. When the admin listener answers `GET /admin/v1/status`, the table is live. Otherwise it is the config file and marked not live. JWKS fetch times are not invented. `emgp-gateway doctor -c FILE` prints PASS/FAIL/SKIP lines (config, addresses, upstream TCP, audit path, admin `/healthz` and `/readyz` when reachable) and exits 1 if any check fails.

`telemetry.metrics` is a bool, default false. When true, admin `/metrics` serves a Prometheus text registry (stdlib, no client library). These families are present at zero before any traffic:

- `emgp_requests_total{route,method,outcome,reason}`
- `emgp_request_duration_seconds` (histogram, labels `route` and `method`)
- `emgp_upstream_duration_seconds{route}`
- `emgp_jwks_refresh_total{issuer,result}`
- `emgp_audit_write_failures_total`

When false, observations are dropped and `/metrics` stays empty.

`telemetry.tracing` defaults to `w3c`. That mode forwards a valid inbound `traceparent` (`00-{32 hex}-{16 hex}-{flags}`) unchanged and generates one in that form when the header is missing or invalid. Any other value disables propagation.

Non-loopback admin still needs `admin.token_env` and TLS.
