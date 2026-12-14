# Architecture

emgp-gateway is a Go MCP gateway. It sits between MCP clients and one upstream MCP server per route. It authenticates, authorizes and forwards JSON-RPC over HTTP. It does not implement MCP itself.

This document matches the compiled packages. If they drift, this file or the code is wrong.

## Dependency rule

```
cmd → app → server / pipeline → feature packages → mcp / gwerr / config
```

- `cmd` is the CLI. It loads config and starts `app` and `server`.
- `internal/app/wire.go` is the only place that constructs workstream objects. Workstreams replace stub bodies in their own packages and do not edit `wire.go`.
- Feature packages (`protocol`, `identity/jwt`, `authz`, `upstreamcred`, `ext/tasks`, `ext/events`, `ext/skills`) must not import each other. `identity/jwt` may import `identity/jwks` and `identity/introspection`.
- Core packages import only the Go standard library and this module. `contrib/` holds optional third-party adapters.
- Stages never call the upstream MCP server. Only `proxy.Forwarder` does.

`scripts/check-imports.sh` enforces the graph in CI.

## Request pipeline

```mermaid
flowchart LR
  subgraph Clients
    C1[MCP client / agent]
  end
  subgraph GW[emgp-gateway]
    L[Public listener<br/>/mcp · /.well-known/oauth-protected-resource/* · /healthz · /readyz]
    subgraph P[Pipeline]
      S0[Read body + size limit]
      S1[Authenticate JWT]
      S2[Parse JSON-RPC]
      S3[Transport headers<br/>version · Mcp-Method · Mcp-Name]
      S4[Authorize scopes]
      S5[Extension guards<br/>task owner · cursor open · URI guard]
      F[Forwarder<br/>strip inbound creds · apply upstream cred]
      H[Response hooks<br/>discover filter · record task owner · seal cursor]
    end
    AU[(Audit sink)]
    TS[(Task ownership store)]
    KR[(Cursor key ring)]
    JW[JWKS cache]
    IN[RFC 7662 introspection]
    AD[Admin listener (loopback)<br/>/admin/v1/* · /metrics]
  end
  AS[MCP authorization server<br/>RFC 8414 + JWKS]
  UP[Upstream MCP server]
  C1 --> L --> S0 --> S1 --> S2 --> S3 --> S4 --> S5 --> F --> UP
  UP --> F --> H --> L
  S1 -. keys .-> JW -. fetch .-> AS
  S1 -. introspect .-> IN -. RFC 7662 .-> AS
  S5 <--> TS
  S5 <--> KR
  H --> TS
  H --> KR
  P --> AU
  AD --> AU
```

Check order (ADR-0003):

| Phase | Stage | Rejects with |
|---|---|---|
| 100 | Read body with `http.MaxBytesReader(limits.max_request_bytes)` | 413 / `-32600` `request_too_large` |
| 200 | Authenticate (HTTP headers only) | 401 / `-32001` |
| 300 | Parse. Single JSON-RPC 2.0 object, no batches | 400 / `-32700` or `-32600` |
| 400 | Transport: `Mcp-Method`, `MCP-Protocol-Version`, `Mcp-Name` rules | 400 / `-32020`, 400 / `-32022` |
| 500 | Authorize scopes for (route, method, name) | 403 / `-32003` |
| 600 | Extensions: task owner, cursor open, URI guard | 403 / `-32003` or 400 / `-32602` |
| 900 | Forwarder: strip inbound credentials, apply `CredentialSource`, no redirects | 502 / 504 |
| hooks | Discover filter, task owner record, cursor seal | — |
| always | One audit event per request | — |

A missing protocol header must produce `-32020`, not `-32022`. Order is: missing → mismatch → unsupported.

## Hard rules from the suite

1. Never rewrite task IDs.
2. Stages never call the upstream MCP server. `/readyz` is TCP-only. Nothing on the request path POSTs to upstream `/mcp`.
3. `Mcp-Name` is required only for `tools/call` and `prompts/get` (`params.name`), `resources/read` (`params.uri`) and `tasks/get|update|cancel` (`params.taskId`). Never for `skills/get`, `events/poll` or `*/list`.
4. The canonical resource URI is `servers[].resource` in config, not the listen address.

## Listeners

- Public: `/mcp` (POST), `/healthz`, `/readyz`, RFC 9728 metadata (workstream B). `GET /mcp` returns 405 in M1.
- Admin: loopback by default. Non-loopback needs an admin token and TLS. JSON only. The admin web page is out of scope until after M1.

## Streaming

Responses that no hook inspects are streamed. SSE is flushed as it arrives and is never fully buffered, even if a hook asked to inspect JSON. JSON bodies are buffered, with a cap, only when a hook's `Applies` is true.

## Conformance

The acceptance gate is the vendored EMGP suite v0.3.0. After F0, 13 tests PASS and 24 runnable IDs stay pending for workstreams A–C. 14 planned tests stay SKIP. This is not a certification.

See [contract.md](contract.md) for signatures, [config.md](config.md) for the schema, [extensions.md](extensions.md) for tasks, skills, events and MCP Apps, and [adr/](adr/) for decisions.
