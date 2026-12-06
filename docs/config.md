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

`audit.sink` is `stdout` (default) or `file`.

`audit.path` is the JSONL file appended when `sink` is `file`. The process creates the file if it is missing. The path is required for `file`.

`audit.on_failure` is `fail_closed` (default) or `fail_open`. `fail_closed` answers HTTP 503 `audit_unavailable` and does not return the original result when the sink write fails. `fail_open` logs the write error and the request continues.

`audit.redact_subject` clears `subject` before the event is written. Events never contain tokens, headers, bodies, arguments or cursors. A JWT-shaped string in any audit field is removed. `name` is limited to 256 bytes and `rpc_id` to 128.

Every sink also keeps a ring of the last 1024 sanitized events. `Reader.Recent` filters that ring by outcome, reason and route. `GET /admin/v1/audit` reads this ring. `limit` defaults to 100 and is capped at 1000. `outcome`, `reason`, and `route` are the same filters. A bad query is HTTP 400 JSON.

`admin.conformance_report_path` is the filesystem path of the last EMGP suite JSON report. `GET /admin/v1/conformance` returns that file. An empty path or a missing file is HTTP 404 with a short JSON hint. The response does not include the path. JWT-shaped strings, bearer tokens, and values of secret-named fields are removed before the bytes are written. The suite report is written without tokens; the scrub still runs.

`GET /admin/v1/status` lists each route's enabled extensions and `auth.issuers` from `auth.authorization_servers`. `jwks_fetched_at` and `key_ids` stay empty until JWKS is fetched.

`emgp-gateway status -c FILE` prints a table of those values. Colour is for a TTY only; `--json` is never coloured. When the admin listener answers `GET /admin/v1/status`, the table is live. Otherwise it is the config file and marked not live. JWKS fetch times are not invented. `emgp-gateway doctor -c FILE` prints PASS/FAIL/SKIP lines (config, addresses, upstream TCP, audit path, admin `/healthz` and `/readyz` when reachable) and exits 1 if any check fails.

`telemetry`, `log`, and the admin listener token and TLS are unchanged here. Non-loopback admin still needs `admin.token_env` and TLS.
