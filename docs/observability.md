# Observability

Logs, metrics, traces and audit records the gateway emits. Fields live in [config.md](config.md). Reasons live in [errors.md](errors.md). There is no OpenTelemetry exporter in this tree. Optional OTel export belongs in a separate module under `contrib/` (ADR-0010).

Tokens, `Authorization` headers, bodies, arguments and cursors must not appear in logs or audit events. A test in `internal/server` greps a minted token out of both.

## Logs

`log/slog`. Default format is JSON to stderr. `log.level` is `debug`, `info`, `warn` or `error`. `log.format` is `json` or `text`.

Startup lines include `version`, `digest` and `listen`. Reload and listen errors go to the same logger. Request handling writes an error line when writing the HTTP response fails, and when an audit write fails, with `request_id`. The durable per-request record is the audit event, not a request log line.

## Metrics

Set `telemetry.metrics` to true. `GET /metrics` on the admin listener then serves Prometheus text (`text/plain; version=0.0.4`). The registry is stdlib. There is no Prometheus client library in the core module.

Families are present at zero before any traffic:

| Name | Type | Labels |
|---|---|---|
| `emgp_requests_total` | counter | `route`, `method`, `outcome`, `reason` |
| `emgp_request_duration_seconds` | histogram | `route`, `method` |
| `emgp_upstream_duration_seconds` | histogram | `route` |
| `emgp_jwks_refresh_total` | counter | `issuer`, `result` |
| `emgp_audit_write_failures_total` | counter | none |

When `telemetry.metrics` is false (the default), observations are dropped and `/metrics` stays empty.

Admin `/metrics` is not on the public listener.

## Traces

`telemetry.tracing` defaults to `w3c`. In that mode the pipeline:

1. Accepts a valid inbound `traceparent` (`00-{32 lowercase hex}-{16 lowercase hex}-{2 hex flags}`, non-zero ids) and forwards it unchanged.
2. Generates one in that form when the header is missing or invalid.
3. Stores the trace id on the audit event as `trace_id`.

Any other `telemetry.tracing` value disables propagation. There is no span exporter.

## Audit

One event per request. `audit.sink` is `stdout` (default) or `file`. `file` appends JSONL at `audit.path` (mode `0600`, created if missing).

`audit.on_failure` is `fail_closed` (default) or `fail_open`. `fail_closed` answers HTTP 503 `audit_unavailable` and does not return the original result when the sink write fails. `fail_open` logs the write error and the request continues.

`audit.redact_subject` clears `subject` before the event is written. A JWT-shaped string in any audit field is removed. `name` is limited to 256 bytes and `rpc_id` to 128.

Event fields (see `internal/audit.Event`): `time`, `request_id`, `rpc_id`, `trace_id`, `route`, `method`, `name`, `principal_key`, `subject`, `client_id`, `principal_type`, `outcome`, `reason`, `stage`, `http_status`, `rpc_code`, `upstream_called`, `upstream_status`, `duration_ms`, `protocol_version`, `gateway_version`, `config_digest`.

Every sink also keeps a ring of the last 1024 sanitized events. `GET /admin/v1/audit` reads that ring. `limit` defaults to 100 and is capped at 1000. Query `outcome`, `reason` and `route` filter the ring. A bad query is HTTP 400 JSON.

`GET /admin/v1/status` is live process status (version, digest, routes, issuers). `GET /admin/v1/conformance` returns the file at `admin.conformance_report_path` after scrubbing JWT-shaped strings. An empty path or a missing file is HTTP 404.

`make conformance` passes `--audit artifacts/audit.jsonl` to `tools/conformance-gate`. The gate requires each denial id already in the ledger to have one matching deny event, and rejects a JWT-shaped string in that file.
