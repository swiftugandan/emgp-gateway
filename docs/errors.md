# Error reasons

Machine-readable `gwerr.Error` reasons. `mcp.WriteError` puts `reason`, `hint`, `docs` and `retryable` in `error.data`.

<!-- owner: F0 -->

## request_too_large

HTTP 413, JSON-RPC `-32600`. The body exceeded `limits.max_request_bytes`. Nothing is sent upstream. The audit event still records `rpc_id` when that field was fully present in the bytes read before the limit.

## parse_error

HTTP 400, JSON-RPC `-32700`. The body is not valid JSON.

## invalid_request

HTTP 400, JSON-RPC `-32600`. The body is JSON but not a single JSON-RPC 2.0 object with object `params`.

## internal_error

HTTP 500, JSON-RPC `-32603`. An unexpected failure. Retryable.

## upstream_unavailable

HTTP 502, JSON-RPC `-32603`. The upstream MCP server could not be reached. Retryable.

## upstream_timeout

HTTP 504, JSON-RPC `-32603`. The upstream exceeded `limits.upstream_timeout`. Retryable.

## upstream_response_too_large

HTTP 502, JSON-RPC `-32603`. A buffered upstream body exceeded `limits.max_response_bytes`.

<!-- owner: A -->

Protocol reasons (`header_missing`, `header_mismatch`, `unsupported_protocol_version`, `batch_not_supported`) are added by workstream A.

<!-- owner: B -->

Operator guide: [auth.md](auth.md).

## missing_token

HTTP 401, JSON-RPC `-32001`. No `Authorization: Bearer` header. `WWW-Authenticate` is `Bearer resource_metadata="<url>"`. Nothing is sent upstream.

## invalid_token

HTTP 401, JSON-RPC `-32001`. The bearer token failed JWT validation (malformed, wrong `typ`, untrusted `iss`, wrong `aud`, expired, unknown `kid`, bad signature). `WWW-Authenticate` includes `error="invalid_token"` and `resource_metadata`. Nothing is sent upstream.

## insufficient_scope

HTTP 403, JSON-RPC `-32003`. The principal is authenticated but lacks a required scope. `WWW-Authenticate` includes `error="insufficient_scope"` and `scope`. `error.data.required_scopes` lists the scopes. Nothing is sent upstream.

<!-- owner: C -->

## task_not_owned

HTTP 403, JSON-RPC `-32003`. `tasks/get`, `tasks/update` or `tasks/cancel` named a task this principal does not own, or a task the gateway has no record of. Both cases use this reason so a caller cannot probe whether a task id exists. Nothing is sent upstream. Task ids are never rewritten.

## cursor_not_owned

HTTP 403, JSON-RPC `-32003`. `events/poll` presented a sealed cursor bound to a different principal. Nothing is sent upstream.

## invalid_cursor

HTTP 400, JSON-RPC `-32602`. `events/poll` presented a cursor that is malformed, forged or expired. A null or missing cursor is forwarded as is. Nothing is sent upstream for a bad cursor.

## unsafe_resource_uri

HTTP 400, JSON-RPC `-32602`. `resources/read` or `skills/get` named a URI with `.` or `..` segments (including percent-encoded forms), encoded `/` or `\`, a backslash, a NUL or control character, or more than 2048 bytes. Nothing is sent upstream. Skill bodies and digests are not rewritten.

<!-- owner: D -->

## audit_unavailable

HTTP 503, JSON-RPC `-32603`. The audit sink could not record the request and `audit.on_failure` is `fail_closed`. The gateway does not return the original result. Retryable. Check `audit.sink` and `audit.path`.
