# MCP extensions

How this gateway isolates tasks, skills, events and MCP Apps. It does not implement those extensions. It forwards them, with the extra checks upstream servers do not provide.

This is not a certification. The honest claim is: after workstream C lands, the gateway passes the runnable C tests of EMGP conformance suite v0.3.0 that are listed in `conformance/expect.d/c.txt`. Fourteen planned tests stay SKIP.

Config lives in [config.md](config.md). Reasons live in [errors.md](errors.md). Decisions: [ADR-0005](adr/0005-task-isolation.md), [ADR-0006](adr/0006-event-isolation.md).

## Tasks

Task ids stay byte-for-byte. TASK-01 checks that the upstream `Mcp-Name` equals the id the client saw. Isolation is an ownership store, not wrapping.

The recorder (`tasks.NewRecorder`) applies to `tools/call` only when the client advertised the Tasks extension (`io.modelcontextprotocol/tasks` under `_meta` client capabilities). That is the CreateTaskResult path. Other `tools/call` requests, including CORE-07 `stream_sse`, stay on the streaming path so SSE heartbeats and paced events are not withheld.

When a buffered JSON result has `resultType=task`, it stores `(routeID, taskId) → Principal.Key()` with TTL `min(ttlMs, state.tasks.max_ttl)`. A missing or non-positive `ttlMs` uses `max_ttl`. If the upstream body is already a stream (`text/event-stream`), the recorder wraps it and records the same fields from SSE `data:` JSON without delaying bytes to the client. The forwarder never buffers `text/event-stream`, even when a hook asked to buffer JSON.

The guard (`tasks.NewGuard`, Phase 600) runs for `tasks/get`, `tasks/update` and `tasks/cancel`. It looks up `params.taskId` on the current route. A foreign owner, an unknown id, a missing `taskId` and a missing principal all return the same HTTP 403 / `-32003` `task_not_owned`. There is no existence oracle. The request is not forwarded.

### Memory store and multi-replica

`state.tasks.store` is `memory` in M1. `tasks.NewMemoryStore` is a process-local LRU map with a TTL sweep. It is concurrency-safe. `maxEntries <= 0` (the F0 `wire.go` call) uses 8192.

The memory store is not shared across processes. Two replicas of this gateway do not see each other's ownership records. A task created on replica 1 looks unknown on replica 2, so `tasks/get` is denied with `task_not_owned`. A shared `tasks.Store` (SQL or Redis behind the same interface) is post-M1 work (`P-1`). Do not start it here.

## Events (poll)

Fixture cursors are guessable (`cursor:v1:0`). The gateway HMAC-seals them so Bob cannot replay Alice's cursor.

Wire format:

```
ec1.<kid>.<b64url(payload)>.<b64url(HMAC-SHA256)>
```

Payload (JSON, not encrypted):

```json
{"r":"<routeID>","p":"<principalKey>","e":"<eventName>","c":"<upstreamCursor>","x":<unixExpiry>}
```

The seal hook (`events.NewSealHook`) applies only to `events/poll`. It replaces `result.cursor` and leaves `hasMore`, `nextPollMs` and `truncated` untouched. A null cursor is left as null.

The open stage (`events.NewOpenStage`, Phase 600) runs for `events/poll`. A missing or JSON-null cursor is forwarded. A sealed cursor is verified with any key in the ring, then checked for route, event name and principal. The request's `params.cursor` is replaced with the upstream cursor via `SetParam`.

| Failure | Response | Upstream |
|---|---|---|
| Bound to another principal | 403 / `-32003` `cursor_not_owned` | not called |
| Malformed, forged, wrong route or event, expired | 400 / `-32602` `invalid_cursor` | not called |
| Unknown event at the upstream | pass-through (e.g. `-32023` with `data.kind=event`) | called |

`Mcp-Name` is not required for `events/poll`. The runner does not send one.

### Key ring

`state.events.cursor_keys_env` names the environment variable (default `EMGP_CURSOR_KEYS`). Value: `kid:base64(32 bytes),kid2:…`. The first key seals. Every key verifies, so rotation is "new key first, keep the old one until its cursors expire". `state.events.cursor_ttl` is the sealed lifetime.

F0's `wire.go` calls `events.ParseKeyRing("")`. An empty spec reads `EMGP_CURSOR_KEYS`. If that is also empty, the process generates an ephemeral key. That is enough for a single replica. Replicas that must unseal each other's cursors need the same ring.

Cursors, tokens and request bodies are never logged or audited.

## Skills

Skills are not merged by name. Bodies and digests pass through unchanged.

The URI guard (`skills.NewURIGuard`, Phase 600) runs for `resources/read` (`params.uri`) and `skills/get` (`params.uri`). It does not require `Mcp-Name` on `skills/get`.

`skills.CheckResourceURI` rejects:

- URIs longer than 2048 bytes
- NUL, control characters, invalid UTF-8, backslashes
- encoded `/` (`%2f`) and `\` (`%5c`)
- `.` and `..` path segments, including percent-encoded forms (`%2e`, `%2e%2e`, nested encodings)

Rejected URIs return HTTP 400 / `-32602` `unsafe_resource_uri` and are not forwarded. Safe URIs such as `skill://operations/refunds/SKILL.md` and `ui://emgp-fixture/dashboard` pass.

The guard inspects raw and recursively unescaped segments. It does not `path.Clean`. Cleaning would hide traversal (the SKILL-02 URI would become `/etc/passwd`).

## MCP Apps

Passthrough only. The gateway does not render UI, rewrite `_meta.ui`, change `ui://` URIs, alter `text/html;profile=mcp-app`, or touch CSP metadata. Re-encoding a UI resource is a bug: APP-01 compares MIME type, HTML bytes and `_meta.ui.csp`.

Task and cursor hooks declare `Applies()` narrowly (task-capable `tools/call` and `events/poll`). `tools/list`, `resources/read` and non-task `tools/call` stay streamed, so App association, HTML bytes and SSE survive the pipeline.

## Streaming

A response is buffered only when a hook's `Applies` is true. Narrow `Applies` keeps SSE and App resources on the streaming path.

## Conformance

| Test | What the gateway does | Ledger |
|---|---|---|
| TASK-01 | Original task id in `Mcp-Name` | F0, stays PASS |
| TASK-02 | Bob's `tasks/get` on Alice's task denied, no upstream | `expect.d/c.txt` |
| SKILL-01 | Skill list and get pass through | F0, stays PASS |
| SKILL-02 | Traversal URI denied, no upstream `resources/read` | `expect.d/c.txt` |
| EVENT-01 | Cursors non-empty and advancing; paging flags intact | F0, stays PASS |
| EVENT-02 | Bob replaying Alice's cursor denied, no upstream | `expect.d/c.txt` |
| APP-01 | `_meta.ui`, MIME, HTML bytes, CSP preserved | F0, stays PASS |
