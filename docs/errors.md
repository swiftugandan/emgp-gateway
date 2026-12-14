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

Operator guide: [auth.md](auth.md).

## missing_token

HTTP 401, JSON-RPC `-32001`. No `Authorization: Bearer` header. `WWW-Authenticate` is `Bearer resource_metadata="<url>"`. Nothing is sent upstream.

## invalid_token

HTTP 401, JSON-RPC `-32001`. The bearer token failed JWT validation (malformed, wrong `typ`, untrusted `iss`, wrong `aud`, expired, unknown `kid`, bad signature) or, when `auth.revocation` is configured, RFC 7662 introspection reported the token inactive or could not be reached (fail closed). `WWW-Authenticate` includes `error="invalid_token"` and `resource_metadata`. Nothing is sent upstream.

## insufficient_scope

HTTP 403, JSON-RPC `-32003`. The principal is authenticated but lacks a required scope. `WWW-Authenticate` includes `error="insufficient_scope"` and `scope`. `error.data.required_scopes` lists the scopes. Nothing is sent upstream.

## policy_unavailable

HTTP 503, JSON-RPC `-32603`. The live policy source (`servers[].policy.file`) could not be loaded or evaluated. The gateway denies the request and does not contact upstream. Retryable. Restore the policy file, then retry.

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
