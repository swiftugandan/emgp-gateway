# Error reasons

Machine-readable `gwerr.Error` reasons. `mcp.WriteError` puts `reason`, `hint`, `docs` and `retryable` in `error.data`.

<!-- owner: F0 -->

## request_too_large

HTTP 413, JSON-RPC `-32600`. The body exceeded `limits.max_request_bytes`. Nothing is sent upstream.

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

Protocol transport rejections happen at pipeline phase 400. Nothing is sent upstream. `error.data` always includes `header`, `expected` and `received` (each string truncated to 256 bytes). Check order for `MCP-Protocol-Version` is missing, then mismatch, then unsupported. A missing header is `-32020`, never `-32022`.

## header_missing

HTTP 400, JSON-RPC `-32020`. A required transport header is absent.

`Mcp-Method` is always required. `MCP-Protocol-Version` is required unless `protocol.allow_legacy_clients` is true. `Mcp-Name` is required only for `tools/call` and `prompts/get` (`params.name`), `resources/read` (`params.uri`), and `tasks/get`, `tasks/update`, `tasks/cancel` (`params.taskId`).

```json
{"jsonrpc":"2.0","id":"core-15","error":{"code":-32020,"message":"Mcp-Method header is required",
 "data":{"reason":"header_missing","header":"Mcp-Method","expected":"tools/call","received":"",
 "hint":"Set Mcp-Method to the JSON-RPC method.","retryable":false,
 "docs":"https://github.com/swiftugandan/emgp-gateway/blob/main/docs/errors.md#header_missing"}}}
```

## header_mismatch

HTTP 400, JSON-RPC `-32020`. A transport header does not equal the body field it must match.

```json
{"jsonrpc":"2.0","id":"core-17","error":{"code":-32020,"message":"Mcp-Name header does not match params.name",
 "data":{"reason":"header_mismatch","header":"Mcp-Name","expected":"echo","received":"not-echo",
 "hint":"Set Mcp-Name to the exact name in params.name.","retryable":false,
 "docs":"https://github.com/swiftugandan/emgp-gateway/blob/main/docs/errors.md#header_mismatch"}}}
```

## unsupported_protocol_version

HTTP 400, JSON-RPC `-32022`. The header is present, matches `_meta` when `_meta` carries a version, and is not in `protocol.supported_versions`. `data.requested` is the header value. `data.supported` is a non-empty list.

```json
{"jsonrpc":"2.0","id":"core-01","error":{"code":-32022,"message":"protocol version is not supported",
 "data":{"reason":"unsupported_protocol_version","header":"MCP-Protocol-Version",
 "expected":"2026-07-28","received":"2099-01-01","requested":"2099-01-01",
 "supported":["2026-07-28"],
 "hint":"Use a protocol date listed in data.supported.","retryable":false,
 "docs":"https://github.com/swiftugandan/emgp-gateway/blob/main/docs/errors.md#unsupported_protocol_version"}}}
```

## batch_not_supported

HTTP 400, JSON-RPC `-32600`. JSON-RPC batches are not accepted. The parse step rejects a top-level array before phase 400. This reason is the protocol name for that rejection.

```json
{"jsonrpc":"2.0","id":null,"error":{"code":-32600,"message":"JSON-RPC batches are not supported",
 "data":{"reason":"batch_not_supported","header":"","expected":"","received":"",
 "hint":"Send a single JSON-RPC 2.0 object, not an array.","retryable":false,
 "docs":"https://github.com/swiftugandan/emgp-gateway/blob/main/docs/errors.md#batch_not_supported"}}}
```

<!-- owner: B -->

Identity reasons (`missing_token`, `invalid_token`, `insufficient_scope`) are added by workstream B.

<!-- owner: C -->

Extension reasons (`task_not_owned`, `cursor_not_owned`, `invalid_cursor`, `unsafe_resource_uri`) are added by workstream C.
