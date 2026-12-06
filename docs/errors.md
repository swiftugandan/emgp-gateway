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

Identity reasons (`missing_token`, `invalid_token`, `insufficient_scope`) are added by workstream B.

<!-- owner: C -->

Extension reasons (`task_not_owned`, `cursor_not_owned`, `invalid_cursor`, `unsafe_resource_uri`) are added by workstream C.

<!-- owner: D -->

## audit_unavailable

HTTP 503, JSON-RPC `-32603`. The audit sink could not record the request and `audit.on_failure` is `fail_closed`. The gateway does not return the original result. Retryable. Check `audit.sink` and `audit.path`.
